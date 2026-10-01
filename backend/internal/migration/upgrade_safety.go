package migration

import (
	"fmt"
	"gorm.io/gorm"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const usageSchemaVersion = "20261001_usage_v1"

type schemaMigration struct {
	Version   string `gorm:"primarykey"`
	AppliedAt time.Time
}

func (schemaMigration) TableName() string { return "schema_migrations" }

// 升级前生成 SQLite 一致性快照，包含 WAL 内容；失败则终止升级。
func backupBeforeUpgrade(db *gorm.DB) error {
	if !db.Migrator().HasTable("request_logs") {
		return nil
	}
	if db.Migrator().HasTable("schema_migrations") {
		var count int64
		if err := db.Model(&schemaMigration{}).Where("version = ?", usageSchemaVersion).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
	}
	var databases []struct {
		Name string
		File string
	}
	if err := db.Raw("PRAGMA database_list").Scan(&databases).Error; err != nil {
		return err
	}
	for _, item := range databases {
		if item.Name != "main" || item.File == "" {
			continue
		}
		dir := filepath.Join(filepath.Dir(item.File), "backups")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		path := filepath.Join(dir, fmt.Sprintf("hydra-before-%s-%s.db", usageSchemaVersion, time.Now().UTC().Format("20060102T150405.000000000")))
		// SQLite 不接受文件名绑定参数，路径由数据库位置生成并转义单引号。
		if err := db.Exec("VACUUM INTO '" + strings.ReplaceAll(path, "'", "''") + "'").Error; err != nil {
			return fmt.Errorf("创建升级备份失败: %w", err)
		}
		if err := os.Chmod(path, 0600); err != nil {
			return err
		}
	}
	return nil
}

func markUsageUpgrade(db *gorm.DB) error {
	if err := db.AutoMigrate(&schemaMigration{}); err != nil {
		return err
	}
	return db.FirstOrCreate(&schemaMigration{Version: usageSchemaVersion, AppliedAt: time.Now()}, schemaMigration{Version: usageSchemaVersion}).Error
}
