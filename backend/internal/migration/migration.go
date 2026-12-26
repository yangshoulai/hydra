package migration

import (
	"fmt"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RunMigrations 初始化或增量升级数据库，保留已有请求日志数据。
func RunMigrations(db *gorm.DB) error {
	if err := backupBeforeUpgrade(db); err != nil {
		return err
	}
	if err := renameLegacyWeightColumns(db); err != nil {
		return fmt.Errorf("重命名历史权重字段失败: %w", err)
	}

	modelsUpgradeNeeded := db.Migrator().HasTable(&models.Model{}) && !db.Migrator().HasColumn(&models.Model{}, "vendor")

	if err := db.AutoMigrate(
		&models.AdminUser{},
		&models.AccessToken{},
		&models.SystemSetting{},
		&models.SettingRevision{},
		&models.Channel{},
		&models.ChannelKey{},
		&models.ChannelModelConfig{},
		&models.ChannelModelConfigEndpointType{},
		&models.Model{},
		&models.ModelCatalogEntry{},
		&models.RequestLog{},
		&models.RequestLogDetail{},
		&models.RequestLogAttempt{},
		&models.RequestUsageRecord{},
		&models.CircuitEvent{},
	); err != nil {
		return fmt.Errorf("初始化数据库表结构失败: %w", err)
	}

	if err := backfillChannelModelConfigEndpointTypes(db); err != nil {
		return fmt.Errorf("迁移渠道模型端点类型失败: %w", err)
	}
	if err := migrateGeminiEndpointTypes(db); err != nil {
		return fmt.Errorf("移除 Gemini 端点配置失败: %w", err)
	}
	if modelsUpgradeNeeded {
		if err := migrateModelVendors(db); err != nil {
			return fmt.Errorf("迁移模型厂商字段失败: %w", err)
		}
	}

	if err := seedDefaultAdmin(db); err != nil {
		return fmt.Errorf("初始化默认管理员失败: %w", err)
	}

	return applyDataMigrations(db)
}

func backfillChannelModelConfigEndpointTypes(db *gorm.DB) error {
	var configs []models.ChannelModelConfig
	if err := db.Find(&configs).Error; err != nil {
		return err
	}
	if len(configs) == 0 {
		return nil
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for _, config := range configs {
			endpointTypes := models.NormalizeEndpointTypes(config.EndpointTypes)
			rows := make([]models.ChannelModelConfigEndpointType, 0, len(endpointTypes))
			for _, endpointType := range endpointTypes {
				if endpointType == "Gemini" {
					continue
				}
				rows = append(rows, models.ChannelModelConfigEndpointType{
					ChannelModelConfigID: config.ID,
					EndpointType:         endpointType,
				})
			}
			if len(rows) == 0 {
				continue
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
				return fmt.Errorf("channel_model_config_id=%d: %w", config.ID, err)
			}
		}
		return nil
	})
}

// migrateGeminiEndpointTypes 仅移除不再支持的协议关联；仅使用该协议的配置停用并保留原始内容。
func migrateGeminiEndpointTypes(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var configs []models.ChannelModelConfig
		if err := tx.Find(&configs).Error; err != nil {
			return err
		}
		for _, config := range configs {
			kept := make([]string, 0, len(config.EndpointTypes))
			hadGemini := false
			for _, typ := range config.EndpointTypes {
				if typ == "Gemini" {
					hadGemini = true
					continue
				}
				kept = append(kept, typ)
			}
			if !hadGemini {
				continue
			}
			if len(kept) == 0 {
				if err := tx.Model(&config).Update("status", "inactive").Error; err != nil {
					return err
				}
			} else if err := tx.Model(&config).Update("endpoint_types", models.EndpointTypes(kept)).Error; err != nil {
				return err
			}
		}
		return tx.Where("endpoint_type = ?", "Gemini").Delete(&models.ChannelModelConfigEndpointType{}).Error
	})
}

func renameLegacyWeightColumns(db *gorm.DB) error {
	type columnRename struct {
		table     string
		oldColumn string
		newColumn string
	}

	renames := []columnRename{
		{table: "channels", oldColumn: "priority", newColumn: "weight"},
		{table: "channel_model_configs", oldColumn: "priority", newColumn: "weight"},
	}

	for _, item := range renames {
		if db.Migrator().HasColumn(item.table, item.newColumn) {
			continue
		}
		if !db.Migrator().HasColumn(item.table, item.oldColumn) {
			continue
		}
		if err := db.Migrator().RenameColumn(item.table, item.oldColumn, item.newColumn); err != nil {
			return fmt.Errorf("%s.%s -> %s: %w", item.table, item.oldColumn, item.newColumn, err)
		}
	}

	return nil
}

func seedDefaultAdmin(db *gorm.DB) error {
	var count int64
	if err := db.Model(&models.AdminUser{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(models.DefaultAdminPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	now := time.Now()
	return db.Create(&models.AdminUser{
		Username:     "hydra",
		PasswordHash: string(hash),
		CreatedAt:    now,
		UpdatedAt:    now,
	}).Error
}

// legacyVendorAliases 旧版内置厂商 ID 与模型库厂商标识的对应关系
var legacyVendorAliases = map[string]string{
	"zai":      "zhipuai",
	"moonshot": "moonshotai",
}

// migrateModelVendors 将旧版 provider_id 迁移为 vendor，并为已有模型开启自动同步。
//
// 旧 providers 表与 provider_id 列保留不删，便于回滚。
func migrateModelVendors(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if tx.Migrator().HasColumn(&models.Model{}, "provider_id") {
			if err := tx.Exec("UPDATE models SET vendor = LOWER(TRIM(provider_id)) WHERE provider_id IS NOT NULL AND TRIM(provider_id) <> ''").Error; err != nil {
				return err
			}
			for legacy, vendor := range legacyVendorAliases {
				if err := tx.Model(&models.Model{}).Where("vendor = ?", legacy).Update("vendor", vendor).Error; err != nil {
					return err
				}
			}
		}
		return tx.Model(&models.Model{}).Where("1 = 1").Updates(map[string]any{
			"auto_sync": true,
			"source":    models.ModelSourceManual,
		}).Error
	})
}
