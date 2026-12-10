package model

import (
	"log"

	"gorm.io/gorm"
)

// AutoMigrate 自动迁移所有表
func AutoMigrate(db *gorm.DB) error {
	log.Println("[model] running auto migration...")
	if err := db.AutoMigrate(
		&User{},
		&Channel{},
		&ChannelModel{},
		&ApiKey{},
		&UsageLog{},
		&UsageStatsDaily{},
	); err != nil {
		return err
	}
	log.Println("[model] auto migration done")
	return nil
}
