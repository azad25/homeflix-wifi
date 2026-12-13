package external

import (
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"path/filepath"
	"testing"
)

func TestUpgradeEnabledCatalog(t *testing.T) {
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, catalogName)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("PRAGMA application_id = 0x48464558").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&Source{}, &Item{}, &Metadata{}); err != nil {
		t.Fatal(err)
	}
	if err = installPreset(db); err != nil {
		t.Fatal(err)
	}
	if err = db.Model(&Source{}).Where("address=?", dhakaOrigin).Update("enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	pool.Close()
	for i := 0; i < 2; i++ {
		db, err = openCatalog(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err = installPreset(db); err != nil {
			t.Fatal(err)
		}
		var src Source
		if err = db.First(&src).Error; err != nil || !src.Enabled {
			t.Fatal("lost provider", err)
		}
		pool, _ = db.DB()
		pool.Close()
	}
}
