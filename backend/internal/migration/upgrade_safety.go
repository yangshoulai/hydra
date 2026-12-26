package migration

import (
	"fmt"
	"gorm.io/gorm"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 需要一次性数据迁移的版本，按顺序执行；最新版本尚未应用时先备份数据库
const (
	usageSchemaVersion    = "20261001_usage_v1"
	keyGroupSchemaVersion = "20261226_drop_key_groups"
	latestSchemaVersion   = keyGroupSchemaVersion
)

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
	if applied, err := migrationApplied(db, latestSchemaVersion); err != nil || applied {
		return err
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
		path := filepath.Join(dir, fmt.Sprintf("hydra-before-%s-%s.db", latestSchemaVersion, time.Now().UTC().Format("20060102T150405.000000000")))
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

func migrationApplied(db *gorm.DB, version string) (bool, error) {
	if !db.Migrator().HasTable("schema_migrations") {
		return false, nil
	}
	var count int64
	err := db.Model(&schemaMigration{}).Where("version = ?", version).Count(&count).Error
	return count > 0, err
}

// applyDataMigrations 执行尚未应用的一次性数据迁移，每个版本与其标记在同一事务内提交。
func applyDataMigrations(db *gorm.DB) error {
	if err := db.AutoMigrate(&schemaMigration{}); err != nil {
		return err
	}
	steps := []struct {
		version string
		run     func(tx *gorm.DB) error
	}{
		{usageSchemaVersion, nil},
		{keyGroupSchemaVersion, migrateKeyGroups},
	}
	for _, step := range steps {
		applied, err := migrationApplied(db, step.version)
		if err != nil {
			return err
		}
		if applied {
			continue
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			if step.run != nil {
				if err := step.run(tx); err != nil {
					return err
				}
			}
			return tx.Create(&schemaMigration{Version: step.version, AppliedAt: time.Now()}).Error
		})
		if err != nil {
			return fmt.Errorf("执行数据迁移 %s 失败: %w", step.version, err)
		}
	}
	return nil
}
