package external

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"os"
)

// The ISP branch installs a dormant, removable preset once per external catalog.
// No lookup, routing change, or network request occurs at startup.
type presetMarker struct {
	Name string `gorm:"primaryKey"`
}

func (presetMarker) TableName() string { return "external_presets" }

func installPreset(db *gorm.DB) error {
	if os.Getenv("HOMEFLIX_EXTERNAL_PRESET") == "off" {
		return nil
	}
	if err := db.AutoMigrate(&presetMarker{}); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&presetMarker{Name: "dhakamovie-v1"})
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		src := Source{Name: "DhakaMovie", Preference: "isp", Origin: Origin{Address: "https://dhakamovie.com", IP: "172.17.50.240"}}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&src).Error
	})
}
