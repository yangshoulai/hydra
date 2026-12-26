package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ChannelModelConfigRepository 渠道模型配置仓储
type ChannelModelConfigRepository struct {
	db *gorm.DB
}

// NewChannelModelConfigRepository 创建渠道模型配置仓储
func NewChannelModelConfigRepository(db *gorm.DB) *ChannelModelConfigRepository {
	return &ChannelModelConfigRepository{db: db}
}

// ModelChannelCount 统一模型关联的渠道数
type ModelChannelCount struct {
	Total  int64 // 全部关联渠道，含已停用，与删除校验口径一致
	Active int64 // 渠道与渠道模型配置均启用
}

// CountChannelsByModels 批量统计一组模型各自关联的渠道数量
func (r *ChannelModelConfigRepository) CountChannelsByModels(ctx context.Context, names []string) (map[string]ModelChannelCount, error) {
	result := make(map[string]ModelChannelCount, len(names))
	if len(names) == 0 {
		return result, nil
	}
	var rows []struct {
		Model  string
		Total  int64
		Active int64
	}
	err := r.db.WithContext(ctx).
		Table("channel_model_configs AS cmc").
		Joins("INNER JOIN channels ch ON ch.id = cmc.channel_id").
		Select("cmc.model AS model, COUNT(DISTINCT cmc.channel_id) AS total, COUNT(DISTINCT CASE WHEN cmc.status = 'active' AND ch.status = 'active' THEN cmc.channel_id END) AS active").
		Where("cmc.model IN ?", names).
		Group("cmc.model").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.Model] = ModelChannelCount{Total: row.Total, Active: row.Active}
	}
	return result, nil
}

// Create 创建模型配置
func (r *ChannelModelConfigRepository) Create(ctx context.Context, config *models.ChannelModelConfig) error {
	config.EndpointTypes = models.NormalizeEndpointTypes(config.EndpointTypes)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(config).Error; err != nil {
			return err
		}
		return replaceEndpointTypeRows(tx, config.ID, config.EndpointTypes)
	})
	if err == nil {
		touchRouteDataVersion()
	}
	return err
}

// FindByID 根据ID查询模型配置
func (r *ChannelModelConfigRepository) FindByID(ctx context.Context, id uint) (*models.ChannelModelConfig, error) {
	var config models.ChannelModelConfig
	err := r.db.WithContext(ctx).First(&config, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &config, nil
}

// FindByChannelAndChannelModel 根据渠道 ID 和渠道模型名查询模型配置
func (r *ChannelModelConfigRepository) FindByChannelAndChannelModel(ctx context.Context, channelID uint, channelModel string) (*models.ChannelModelConfig, error) {
	var config models.ChannelModelConfig
	err := r.db.WithContext(ctx).
		Where("channel_id = ? AND channel_model = ?", channelID, channelModel).
		First(&config).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &config, nil
}

// FindByChannelID 根据渠道ID查询所有模型配置
func (r *ChannelModelConfigRepository) FindByChannelID(ctx context.Context, channelID uint) ([]*models.ChannelModelConfig, error) {
	var configs []*models.ChannelModelConfig
	err := r.db.WithContext(ctx).
		Where("channel_id = ?", channelID).
		Order("model ASC").
		Find(&configs).Error
	return configs, err
}

// ModelConfigStatusCount 模型配置状态统计
type ModelConfigStatusCount struct {
	Active   int64 `json:"active"`
	Inactive int64 `json:"inactive"`
}

// CountByChannelIDAndStatus 统计渠道下各状态模型配置数量
func (r *ChannelModelConfigRepository) CountByChannelIDAndStatus(ctx context.Context, channelID uint) (*ModelConfigStatusCount, error) {
	var counts []struct {
		Status string
		Count  int64
	}

	err := r.db.WithContext(ctx).
		Model(&models.ChannelModelConfig{}).
		Select("status, COUNT(*) as count").
		Where("channel_id = ?", channelID).
		Group("status").
		Scan(&counts).Error

	if err != nil {
		return nil, err
	}

	result := &ModelConfigStatusCount{}
	for _, c := range counts {
		switch c.Status {
		case "active":
			result.Active = c.Count
		case "inactive":
			result.Inactive = c.Count
		}
	}

	return result, nil
}

// Update 更新模型配置
func (r *ChannelModelConfigRepository) Update(ctx context.Context, config *models.ChannelModelConfig) error {
	config.EndpointTypes = models.NormalizeEndpointTypes(config.EndpointTypes)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations, "prompt_tokens", "completion_tokens").Save(config).Error; err != nil {
			return err
		}
		return replaceEndpointTypeRows(tx, config.ID, config.EndpointTypes)
	})
	if err == nil {
		touchRouteDataVersion()
	}
	return err
}

// IncrementTokenUsage 累加模型配置的 token 使用量
func (r *ChannelModelConfigRepository) IncrementTokenUsage(ctx context.Context, id uint, promptTokens, completionTokens int64) error {
	return r.db.WithContext(ctx).
		Model(&models.ChannelModelConfig{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"prompt_tokens":     gorm.Expr("prompt_tokens + ?", promptTokens),
			"completion_tokens": gorm.Expr("completion_tokens + ?", completionTokens),
		}).Error
}

// Delete 删除模型配置
func (r *ChannelModelConfigRepository) Delete(ctx context.Context, id uint) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("channel_model_config_id = ?", id).Delete(&models.ChannelModelConfigEndpointType{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.ChannelModelConfig{}, id).Error
	})
	if err == nil {
		touchRouteDataVersion()
	}
	return err
}

// ApplyChannelChanges 在一个事务内依次删除、更新、新增渠道模型配置（含结构化端点类型），
// 任一步失败整体回滚。先删后增，避免「移除后以同名重新添加」触发 (channel_id, channel_model) 唯一约束。
func (r *ChannelModelConfigRepository) ApplyChannelChanges(
	ctx context.Context,
	deleteIDs []uint,
	updates []*models.ChannelModelConfig,
	adds []*models.ChannelModelConfig,
) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(deleteIDs) > 0 {
			if err := tx.Where("channel_model_config_id IN ?", deleteIDs).Delete(&models.ChannelModelConfigEndpointType{}).Error; err != nil {
				return err
			}
			if err := tx.Delete(&models.ChannelModelConfig{}, deleteIDs).Error; err != nil {
				return err
			}
		}
		for _, config := range updates {
			config.EndpointTypes = models.NormalizeEndpointTypes(config.EndpointTypes)
			if err := tx.Omit(clause.Associations, "prompt_tokens", "completion_tokens").Save(config).Error; err != nil {
				return fmt.Errorf("更新 %s: %w", config.ChannelModel, err)
			}
			if err := replaceEndpointTypeRows(tx, config.ID, config.EndpointTypes); err != nil {
				return err
			}
		}
		for _, config := range adds {
			config.EndpointTypes = models.NormalizeEndpointTypes(config.EndpointTypes)
			if err := tx.Create(config).Error; err != nil {
				return fmt.Errorf("新增 %s: %w", config.ChannelModel, err)
			}
			if err := replaceEndpointTypeRows(tx, config.ID, config.EndpointTypes); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && len(deleteIDs)+len(updates)+len(adds) > 0 {
		touchRouteDataVersion()
	}
	return err
}

// FindByModelNameWithChannel 根据统一模型名查询渠道模型配置（包含渠道信息）
func (r *ChannelModelConfigRepository) FindByModelNameWithChannel(ctx context.Context, modelName string) ([]*models.ChannelModelConfig, error) {
	var configs []*models.ChannelModelConfig
	err := r.db.WithContext(ctx).
		Preload("Channel").
		Where("model = ?", modelName).
		Order("channel_id").
		Find(&configs).Error
	return configs, err
}

// DeleteByChannelID 删除渠道下的所有模型配置
func (r *ChannelModelConfigRepository) DeleteByChannelID(ctx context.Context, channelID uint) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ids []uint
		if err := tx.Model(&models.ChannelModelConfig{}).
			Where("channel_id = ?", channelID).
			Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			if err := tx.Where("channel_model_config_id IN ?", ids).Delete(&models.ChannelModelConfigEndpointType{}).Error; err != nil {
				return err
			}
		}
		return tx.Where("channel_id = ?", channelID).Delete(&models.ChannelModelConfig{}).Error
	})
	if err == nil {
		touchRouteDataVersion()
	}
	return err
}

// ExistsActiveModel 检查是否存在可用的统一模型配置
func (r *ChannelModelConfigRepository) ExistsActiveModel(ctx context.Context, model string, endpointType string) (bool, error) {
	var count int64
	query := r.db.WithContext(ctx).
		Model(&models.ChannelModelConfig{}).
		Joins("INNER JOIN channels ON channels.id = channel_model_configs.channel_id").
		Joins("INNER JOIN channel_model_config_endpoint_types ON channel_model_config_endpoint_types.channel_model_config_id = channel_model_configs.id").
		Where("channel_model_configs.model = ?", model).
		Where("channel_model_configs.status = ?", "active").
		Where("channels.status = ?", "active").
		Where("channel_model_config_endpoint_types.endpoint_type = ?", endpointType)
	err := query.Limit(1).Count(&count).Error
	if err != nil {
		return false, err
	}

	return count > 0, nil
}

func replaceEndpointTypeRows(tx *gorm.DB, configID uint, endpointTypes models.EndpointTypes) error {
	if configID == 0 {
		return fmt.Errorf("channel model config id is required")
	}
	normalized := models.NormalizeEndpointTypes(endpointTypes)
	if err := tx.Where("channel_model_config_id = ?", configID).Delete(&models.ChannelModelConfigEndpointType{}).Error; err != nil {
		return err
	}
	rows := make([]models.ChannelModelConfigEndpointType, 0, len(normalized))
	for _, endpointType := range normalized {
		if _, err := endpoint.Get(endpointType); err != nil {
			continue
		}
		rows = append(rows, models.ChannelModelConfigEndpointType{
			ChannelModelConfigID: configID,
			EndpointType:         endpointType,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}
