package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SystemSettingRepository 系统设置仓储
type SystemSettingRepository struct {
	db *gorm.DB
}

// NewSystemSettingRepository 创建系统设置仓储
func NewSystemSettingRepository(db *gorm.DB) *SystemSettingRepository {
	return &SystemSettingRepository{db: db}
}

// GetByKey 根据 Key 获取设置
func (r *SystemSettingRepository) GetByKey(ctx context.Context, key string) (*models.SystemSetting, error) {
	var setting models.SystemSetting
	err := r.db.WithContext(ctx).
		Where("key = ?", key).
		First(&setting).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &setting, nil
}

// GetAll 获取所有设置
func (r *SystemSettingRepository) GetAll(ctx context.Context) ([]*models.SystemSetting, error) {
	var settings []*models.SystemSetting
	err := r.db.WithContext(ctx).
		Order("key ASC").
		Find(&settings).Error
	return settings, err
}

// Set 设置或更新配置值
func (r *SystemSettingRepository) Set(ctx context.Context, key, value string) error {
	// 执行更新或创建
	result := r.db.WithContext(ctx).
		Model(&models.SystemSetting{}).
		Where("key = ?", key).
		Updates(map[string]any{
			"value": value,
		})

	if result.Error != nil {
		return result.Error
	}

	// 如果没有更新任何行,则创建新记录
	if result.RowsAffected == 0 {
		setting := &models.SystemSetting{
			Key:   key,
			Value: value,
		}
		return r.db.WithContext(ctx).Create(setting).Error
	}

	return nil
}

// Delete 删除配置
func (r *SystemSettingRepository) Delete(ctx context.Context, key string) error {
	return r.db.WithContext(ctx).
		Where("key = ?", key).
		Delete(&models.SystemSetting{}).Error
}

// SetMany 在一个事务内提交整批配置，失败时不会留下部分更新。
func (r *SystemSettingRepository) SetMany(ctx context.Context, values map[string]string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		before := map[string]string{}
		for key := range values {
			var existing models.SystemSetting
			err := tx.Where("key = ?", key).First(&existing).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			before[key] = existing.Value
		}
		oldJSON, err := json.Marshal(before)
		if err != nil {
			return err
		}
		newJSON, err := json.Marshal(values)
		if err != nil {
			return err
		}
		if err := tx.Create(&models.SettingRevision{BeforeJSON: string(oldJSON), AfterJSON: string(newJSON)}).Error; err != nil {
			return err
		}
		for key, value := range values {
			row := models.SystemSetting{Key: key, Value: value}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value"})}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *SystemSettingRepository) LastRevision(ctx context.Context) (*models.SettingRevision, error) {
	var row models.SettingRevision
	err := r.db.WithContext(ctx).Order("id DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}
