package external

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"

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
	config := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	if !fresh {
		// Inspect unknown files strictly read-only before allowing a writable connection.
		check, err := gorm.Open(sqlite.Open(uri.String()+"?mode=ro"), config)
		if err != nil {
			return nil, err
		}
		conn, err := check.DB()
		if err != nil {
			return nil, err
		}
		var marker int
		err = check.Raw("PRAGMA application_id").Scan(&marker).Error
		conn.Close()
		if err != nil || marker != catalogID {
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
	if err := catalog.AutoMigrate(&Source{}, &Item{}, &Metadata{}, &providerIndex{}); err != nil {
		conn.Close()
		return nil, err
	}
	return catalog, nil
}
