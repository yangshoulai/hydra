package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ChannelRepository 渠道仓储
type ChannelRepository struct {
	db         *gorm.DB
	routeCache *routeCache
}

// NewChannelRepository 创建渠道仓储
func NewChannelRepository(db *gorm.DB) *ChannelRepository {
	return &ChannelRepository{db: db, routeCache: newRouteCache(defaultRouteCacheTTL)}
}

// Create 创建渠道
func (r *ChannelRepository) Create(ctx context.Context, channel *models.Channel) error {
	err := r.db.WithContext(ctx).Create(channel).Error
	if err == nil {
		touchRouteDataVersion()
	}
	return err
}

// FindByID 根据ID查询渠道
func (r *ChannelRepository) FindByID(ctx context.Context, id uint) (*models.Channel, error) {
	var channel models.Channel
	err := r.db.WithContext(ctx).
		Preload("ChannelKeys").
		Preload("ModelConfigs", func(db *gorm.DB) *gorm.DB {
			return db.Order("weight DESC, id DESC")
		}).
		First(&channel, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &channel, nil
}

// FindAll 查询所有渠道
func (r *ChannelRepository) FindAll(ctx context.Context) ([]*models.Channel, error) {
	var channels []*models.Channel
	err := r.db.WithContext(ctx).
		Preload("ChannelKeys").
		Preload("ModelConfigs", func(db *gorm.DB) *gorm.DB {
			return db.Order("weight DESC, id DESC")
		}).
		Order("weight ASC, id ASC").
		Find(&channels).Error
	return channels, err
}

// FindActive 查询所有激活的渠道
func (r *ChannelRepository) FindActive(ctx context.Context) ([]*models.Channel, error) {
	var channels []*models.Channel
	err := r.db.WithContext(ctx).
		Where("status = ?", "active").
		Preload("ChannelKeys", "status = ?", "active").
		Preload("ModelConfigs", func(db *gorm.DB) *gorm.DB {
			return db.Where("status = ?", "active").Order("weight DESC, id DESC")
		}).
		Order("weight ASC, id ASC").
		Find(&channels).Error
	return channels, err
}

// Update 更新渠道自身字段；不写入预加载的密钥与模型配置，避免覆盖或复活并发修改的关联数据
func (r *ChannelRepository) Update(ctx context.Context, channel *models.Channel) error {
	err := r.db.WithContext(ctx).Omit(clause.Associations).Save(channel).Error
	if err == nil {
		touchRouteDataVersion()
	}
	return err
}

// Delete 在一个事务内删除渠道及其密钥、模型配置，不依赖数据库外键级联
func (r *ChannelRepository) Delete(ctx context.Context, id uint) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		configIDs := tx.Model(&models.ChannelModelConfig{}).Select("id").Where("channel_id = ?", id)
		if err := tx.Where("channel_model_config_id IN (?)", configIDs).Delete(&models.ChannelModelConfigEndpointType{}).Error; err != nil {
			return err
		}
		if err := tx.Where("channel_id = ?", id).Delete(&models.ChannelModelConfig{}).Error; err != nil {
			return err
		}
		if err := tx.Where("channel_id = ?", id).Delete(&models.ChannelKey{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Channel{}, id).Error
	})
	if err == nil {
		touchRouteDataVersion()
	}
	return err
}

// ChannelFilter 渠道过滤选项
type ChannelFilter struct {
	Name    string // 名称模糊查询
	BaseURL string // Base URL 模糊查询
	Status  string // 状态精确查询
}

// ChannelSortOptions 渠道排序选项
type ChannelSortOptions struct {
	Field     string // 排序字段：id, name, weight, status
	Direction string // 排序方向：asc, desc
}

// ListWithFilter 分页查询渠道列表（带过滤）
func (r *ChannelRepository) ListWithFilter(ctx context.Context, offset, limit int, filter *ChannelFilter, sortOpts *ChannelSortOptions) ([]*models.Channel, int64, error) {
	var channels []*models.Channel
	var total int64

	query := r.db.WithContext(ctx).Model(&models.Channel{})

	// 应用过滤条件
	if filter != nil {
		if filter.Name != "" {
			name := strings.ToLower(filter.Name)
			query = query.Where("LOWER(name) LIKE ?", "%"+name+"%")
		}
		if filter.BaseURL != "" {
			baseURL := strings.ToLower(filter.BaseURL)
			query = query.Where("LOWER(base_url) LIKE ?", "%"+baseURL+"%")
		}
		if filter.Status != "" {
			query = query.Where("status = ?", filter.Status)
		}
	}

	// 查询总数
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// 构建排序
	orderBy := "weight ASC, id DESC" // 默认排序
	if sortOpts != nil && sortOpts.Field != "" {
		direction := "ASC"
		if sortOpts.Direction == "desc" {
			direction = "DESC"
		}

		// 验证排序字段，防止 SQL 注入
		allowedFields := map[string]bool{
			"id":     true,
			"name":   true,
			"weight": true,
			"status": true,
		}

		if allowedFields[sortOpts.Field] {
			orderBy = sortOpts.Field + " " + direction
		}
	}

	// 分页查询
	err := query.
		Preload("ChannelKeys").
		Preload("ModelConfigs", func(db *gorm.DB) *gorm.DB {
			return db.Order("weight DESC, id DESC")
		}).
		Offset(offset).
		Limit(limit).
		Order(orderBy).
		Find(&channels).Error

	return channels, total, err
}

// FindByModel 根据统一模型名查询所有支持该模型的渠道
func (r *ChannelRepository) FindByModel(ctx context.Context, unifiedModel string, endpointType string, _ bool) ([]models.Channel, error) {
	cacheKey := routeCacheKey{model: unifiedModel, endpointType: endpointType}
	version := currentRouteDataVersion()
	if cached, ok := r.routeCache.get(cacheKey, version); ok {
		return cached, nil
	}

	var channels []models.Channel

	// 子查询:找到所有支持该模型的 channel_id
	query := r.db.WithContext(ctx).
		Select("DISTINCT channels.*").
		Joins("INNER JOIN channel_model_configs ON channel_model_configs.channel_id = channels.id").
		Joins("INNER JOIN channel_model_config_endpoint_types ON channel_model_config_endpoint_types.channel_model_config_id = channel_model_configs.id").
		Joins("INNER JOIN channel_keys ON channel_keys.channel_id = channels.id AND channel_keys.status = ?", "active").
		Where("channel_model_configs.model = ?", unifiedModel).
		Where("channel_model_config_endpoint_types.endpoint_type = ?", endpointType).
		Where("channel_model_configs.status = ?", "active").
		Where("channels.status = ?", "active")
	modelConfigCondition := "model = ? AND status = ?"
	modelConfigArgs := []any{unifiedModel, "active"}
	err := query.
		Preload("ChannelKeys", "status = ?", "active").
		Preload("ModelConfigs", func(db *gorm.DB) *gorm.DB {
			return db.
				Joins("INNER JOIN channel_model_config_endpoint_types ON channel_model_config_endpoint_types.channel_model_config_id = channel_model_configs.id").
				Where(modelConfigCondition, modelConfigArgs...).
				Where("channel_model_config_endpoint_types.endpoint_type = ?", endpointType).
				Order("channel_model_configs.weight DESC, channel_model_configs.id DESC")
		}).
		Order("channels.weight DESC, channels.id DESC").
		Find(&channels).Error

	if err == nil {
		r.routeCache.set(cacheKey, channels, version)
	}
	return channels, err
}

// BatchUpdate 在单个事务内批量更新渠道字段（仅允许 status / weight）；任一 ID 不存在时整体失败
func (r *ChannelRepository) BatchUpdate(ctx context.Context, ids []uint, updates map[string]any) error {
	for key := range updates {
		if key != "status" && key != "weight" {
			return fmt.Errorf("unsupported batch field: %s", key)
		}
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&models.Channel{}).Where("id IN ?", ids).Count(&count).Error; err != nil {
			return err
		}
		if int(count) != len(ids) {
			return gorm.ErrRecordNotFound
		}
		return tx.Model(&models.Channel{}).Where("id IN ?", ids).Updates(updates).Error
	})
	if err == nil {
		touchRouteDataVersion()
	}
	return err
}

// FindByName 按名称查询渠道（不预加载关联）；不存在时返回 (nil, nil)
func (r *ChannelRepository) FindByName(ctx context.Context, name string) (*models.Channel, error) {
	var channel models.Channel
	err := r.db.WithContext(ctx).Where("name = ?", name).First(&channel).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &channel, nil
}
