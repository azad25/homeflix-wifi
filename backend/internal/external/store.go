package external

import (
	"encoding/binary"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// "HFEX". Never adopt or migrate a file we did not create.
const catalogID = 0x48464558
const catalogName = "external.sqlite"

func openCatalog(dir string) (*gorm.DB, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("set HOMEFLIX_EXTERNAL_DIR to a dedicated absolute directory")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, catalogName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	fresh := err == nil
	if fresh {
		if err := f.Close(); err != nil {
			return nil, err
		}
	} else if !os.IsExist(err) {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular catalog file")
	}
	uri := url.URL{Scheme: "file", Path: path}
	if !fresh {
		// Opening in SQLite mode=ro prevents recovery of a hot rollback journal.
		// Inspect the file header without invoking SQLite first. The application ID
		// is a big-endian 32-bit integer at offset 68.
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		var header [72]byte
		_, err = io.ReadFull(file, header[:])
		file.Close()
		if err != nil || string(header[:16]) != "SQLite format 3\x00" || binary.BigEndian.Uint32(header[68:]) != catalogID {
			return nil, errors.New("refusing to modify an unrecognized SQLite file")
		}
	}
	catalog, err := gorm.Open(sqlite.Open(uri.String()+"?mode=rw&_busy_timeout=3000"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	conn, err := catalog.DB()
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1)
	if fresh {
		if err := catalog.Exec("PRAGMA application_id = 0x48464558").Error; err != nil {
			conn.Close()
			return nil, err
		}
	}
	// Reading through the writable handle allows SQLite to roll back an
	// interrupted transaction. Check the recovered ID before any migrations.
	var marker int
	if err := conn.QueryRow("PRAGMA application_id").Scan(&marker); err != nil {
		conn.Close()
		return nil, err
	}
	if marker != catalogID {
		conn.Close()
		return nil, errors.New("refusing to modify an unrecognized SQLite file")
	}
	if err := catalog.AutoMigrate(&Source{}, &Item{}, &Metadata{}, &providerIndex{}, &activity{}, &migration{}, &subtitleRow{}); err != nil {
		conn.Close()
		return nil, err
	}
	// Episode and progress reads must not scan the provider's entire catalog.
	for _, index := range []string{
		"CREATE INDEX IF NOT EXISTS idx_external_pending ON external_titles(coalesce(auto_after,0),year DESC,id DESC)",
		"CREATE INDEX IF NOT EXISTS idx_external_series_tmdb ON external_titles(source_id,tmdb,season,episode)",
		"CREATE INDEX IF NOT EXISTS idx_external_series_title ON external_titles(source_id,lower(trim(title)),coalesce(year,0),season,episode)",
		"CREATE INDEX IF NOT EXISTS idx_external_metadata_logo ON external_metadata(coalesce(logo,''),date)",
	} {
		if err := catalog.Exec(index).Error; err != nil {
			conn.Close()
			return nil, err
		}
	}
	if err := runOnce(catalog, "tmdb-match-v2", recheckMatches); err != nil {
		conn.Close()
		return nil, err
	}
	return catalog, nil
}

// migration records one-time changes to ISP rows in external.sqlite.
type migration struct {
	Name string `gorm:"primaryKey"`
	At   int64
}

func (migration) TableName() string { return "external_migrations" }

func runOnce(db *gorm.DB, name string, change func(*gorm.DB) error) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&migration{}).Where("name=?", name).Count(&n).Error; err != nil || n > 0 {
			return err
		}
		if err := change(tx); err != nil {
			return err
		}
		return tx.Create(&migration{Name: name, At: time.Now().Unix()}).Error
	})
}

// recheckMatches queues every ISP title for the newer TMDB matcher: titles
// that never matched first, then matched ones, which gain trailers, cast
// photos and episode stills. Only the queue time changes; nothing is removed.
func recheckMatches(tx *gorm.DB) error {
	if err := tx.Model(&Item{}).Where("coalesce(auto_key,'')='' AND coalesce(auto_after,0)>0").Update("auto_after", 0).Error; err != nil {
		return err
	}
	return tx.Model(&Item{}).Where("coalesce(auto_key,'')!='' AND coalesce(auto_after,0)>1").Update("auto_after", 1).Error
}
