package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/gorm"
)

// ModelRepository 统一模型仓储
type ModelRepository struct {
	db *gorm.DB
}

// NewModelRepository 创建统一模型仓储
func NewModelRepository(db *gorm.DB) *ModelRepository {
	return &ModelRepository{
		db: db,
	}
}

// Create 创建统一模型
func (r *ModelRepository) Create(ctx context.Context, model *models.Model) error {
	return r.db.WithContext(ctx).Create(model).Error
}

// FindByID 根据 ID 查询统一模型
func (r *ModelRepository) FindByID(ctx context.Context, id uint) (*models.Model, error) {
	var model models.Model
	err := r.db.WithContext(ctx).First(&model, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &model, nil
}

// List 查询全部统一模型
func (r *ModelRepository) List(ctx context.Context) ([]models.Model, error) {
	var list []models.Model
	err := r.db.WithContext(ctx).Order("name ASC").Find(&list).Error
	return list, err
}

// ListAutoSync 查询开启自动同步的统一模型
func (r *ModelRepository) ListAutoSync(ctx context.Context) ([]models.Model, error) {
	var list []models.Model
	err := r.db.WithContext(ctx).Where("auto_sync = ?", true).Find(&list).Error
	return list, err
}

// ModelFilter 模型过滤选项
type ModelFilter struct {
	Name       string // 模型名称/展示名称模糊查询
	Vendor     string // 厂商精确查询
	Capability string // 能力：reasoning、tool_call、structured_output、attachment、vision、open_weights
	Source     string // 来源：manual、catalog
}

// ModelSortOptions 模型排序选项
type ModelSortOptions struct {
	Field     string // 排序字段：id, name, vendor, context_window, input_price, output_price
	Direction string // 排序方向：asc, desc
}

var modelSortFields = map[string]string{
	"id":             "id",
	"name":           "name",
	"vendor":         "vendor",
	"context_window": "context_window",
	"input_price":    "input_price",
	"output_price":   "output_price",
	"created_at":     "created_at",
}

// capabilityCondition 将能力过滤转换为 SQL 条件，未知能力返回空串
func capabilityCondition(capability string) string {
	switch capability {
	case "reasoning", "tool_call", "structured_output", "attachment", "open_weights":
		return capability + " = 1"
	case "vision":
		return `input_modalities LIKE '%"image"%'`
	case "image_output":
		return `output_modalities LIKE '%"image"%'`
	default:
		return ""
	}
}

func applyModelFilter(query *gorm.DB, filter *ModelFilter) *gorm.DB {
	if filter == nil {
		return query
	}
	if filter.Name != "" {
		name := "%" + strings.ToLower(filter.Name) + "%"
		query = query.Where("LOWER(name) LIKE ? OR LOWER(display_name) LIKE ?", name, name)
	}
	if filter.Vendor != "" {
		query = query.Where("vendor = ?", filter.Vendor)
	}
	if cond := capabilityCondition(filter.Capability); cond != "" {
		query = query.Where(cond)
	}
	if filter.Source != "" {
		query = query.Where("source = ?", filter.Source)
	}
	return query
}

// ListWithFilter 分页查询模型列表（带过滤和排序）
func (r *ModelRepository) ListWithFilter(
	ctx context.Context,
	offset, limit int,
	filter *ModelFilter,
	sortOpts *ModelSortOptions,
) ([]models.Model, int64, error) {
	var total int64
	if err := applyModelFilter(r.db.WithContext(ctx).Model(&models.Model{}), filter).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	orderBy := "vendor ASC, name ASC"
	if sortOpts != nil {
		if column, ok := modelSortFields[sortOpts.Field]; ok {
			direction := "ASC"
			if sortOpts.Direction == "desc" {
				direction = "DESC"
			}
			orderBy = column + " " + direction + ", name ASC"
		}
	}

	query := applyModelFilter(r.db.WithContext(ctx).Model(&models.Model{}), filter).Order(orderBy)
	if limit > 0 {
		query = query.Offset(offset).Limit(limit)
	}

	var modelList []models.Model
	if err := query.Find(&modelList).Error; err != nil {
		return nil, 0, err
	}
	return modelList, total, nil
}

// VendorCount 厂商及其模型数
type VendorCount struct {
	Vendor string `json:"vendor"`
	Count  int64  `json:"count"`
}

// CountByVendor 统计各厂商下的统一模型数
func (r *ModelRepository) CountByVendor(ctx context.Context) ([]VendorCount, error) {
	var rows []VendorCount
	err := r.db.WithContext(ctx).
		Model(&models.Model{}).
		Select("vendor, COUNT(*) AS count").
		Group("vendor").
		Order("vendor ASC").
		Scan(&rows).Error
	return rows, err
}

// ModelStats 统一模型概览统计
type ModelStats struct {
	Total    int64 `json:"total"`
	Linked   int64 `json:"linked"`
	AutoSync int64 `json:"auto_sync"`
	Routable int64 `json:"routable"`
}

// Stats 统计统一模型概览
func (r *ModelRepository) Stats(ctx context.Context) (*ModelStats, error) {
	var stats ModelStats
	db := r.db.WithContext(ctx)
	if err := db.Model(&models.Model{}).Count(&stats.Total).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&models.Model{}).Where("catalog_id IS NOT NULL AND catalog_id <> ''").Count(&stats.Linked).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&models.Model{}).Where("auto_sync = ?", true).Count(&stats.AutoSync).Error; err != nil {
		return nil, err
	}
	routes, err := r.ListServableRoutes(ctx, "")
	if err != nil {
		return nil, err
	}
	routable := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		routable[route.Model] = struct{}{}
	}
	stats.Routable = int64(len(routable))
	return &stats, nil
}

// ExistingNames 返回给定名称中已存在的统一模型名（小写）
func (r *ModelRepository) ExistingNames(ctx context.Context, names []string) (map[string]bool, error) {
	result := make(map[string]bool, len(names))
	if len(names) == 0 {
		return result, nil
	}
	lowered := make([]string, 0, len(names))
	for _, name := range names {
		lowered = append(lowered, strings.ToLower(name))
	}
	var found []string
	if err := r.db.WithContext(ctx).Model(&models.Model{}).Where("LOWER(name) IN ?", lowered).Pluck("LOWER(name)", &found).Error; err != nil {
		return nil, err
	}
	for _, name := range found {
		result[name] = true
	}
	return result, nil
}

// ServableRoute 一条可路由的「统一模型 → 渠道模型配置 → 渠道密钥」组合
type ServableRoute struct {
	Model    string
	ConfigID uint
	KeyID    uint
}

// ListServableRoutes 查询结构上可路由的组合，条件与代理路由（FindByModel + ChannelSelector）一致：
// 统一模型存在、渠道与渠道模型配置均启用、配置至少声明一个端点类型（指定 endpointType 时须包含该类型），
// 且渠道下存在启用的、分组属于该配置密钥分组的密钥。熔断等运行时状态由调用方再过滤。
func (r *ModelRepository) ListServableRoutes(ctx context.Context, endpointType string) ([]ServableRoute, error) {
	endpointCond := ""
	args := []any{}
	if endpointType != "" {
		endpointCond = " AND et.endpoint_type = ?"
		args = append(args, endpointType)
	}
	query := `SELECT cmc.model AS model, cmc.id AS config_id, k.id AS key_id
FROM channel_model_configs cmc
INNER JOIN models m ON m.name = cmc.model
INNER JOIN channels ch ON ch.id = cmc.channel_id AND ch.status = 'active'
INNER JOIN channel_keys k ON k.channel_id = ch.id AND k.status = 'active'
  AND k.channel_key_group IN (SELECT value FROM json_each(COALESCE(NULLIF(cmc.key_groups, ''), '["Default"]')))
WHERE cmc.status = 'active'
  AND EXISTS (SELECT 1 FROM channel_model_config_endpoint_types et WHERE et.channel_model_config_id = cmc.id` + endpointCond + `)`
	var routes []ServableRoute
	err := r.db.WithContext(ctx).Raw(query, args...).Scan(&routes).Error
	return routes, err
}

// ListByNames 按名称批量查询统一模型（按名称排序）
func (r *ModelRepository) ListByNames(ctx context.Context, names []string) ([]models.Model, error) {
	var list []models.Model
	if len(names) == 0 {
		return list, nil
	}
	err := r.db.WithContext(ctx).Where("name IN ?", names).Order("name ASC").Find(&list).Error
	return list, err
}

// ModelPrice 统一模型价格（美元 / 百万 Token）
type ModelPrice struct {
	Name            string
	InputPrice      *float64
	OutputPrice     *float64
	CacheReadPrice  *float64
	CacheWritePrice *float64
}

// ListPrices 查询配置了价格的统一模型
func (r *ModelRepository) ListPrices(ctx context.Context) ([]ModelPrice, error) {
	var rows []ModelPrice
	err := r.db.WithContext(ctx).
		Model(&models.Model{}).
		Select("name, input_price, output_price, cache_read_price, cache_write_price").
		Where("input_price IS NOT NULL OR output_price IS NOT NULL").
		Scan(&rows).Error
	return rows, err
}

// ListWithActiveChannelConfigs 查询有激活渠道配置的统一模型列表
// 返回在 models 表中存在，且在 channel_model_configs 中有配置，
// 且配置的渠道是 active 状态，且 channel_model_config 本身也是 active 状态的模型
func (r *ModelRepository) ListWithActiveChannelConfigs(ctx context.Context) ([]models.Model, error) {
	var modelList []models.Model
	err := r.db.WithContext(ctx).
		Distinct("models.*").
		Table("models").
		Joins("INNER JOIN channel_model_configs ON channel_model_configs.model = models.name").
		Joins("INNER JOIN channels ON channel_model_configs.channel_id = channels.id").
		Where("channel_model_configs.status = ?", "active").
		Where("channels.status = ?", "active").
		Order("models.created_at DESC").
		Find(&modelList).Error
	if err != nil {
		return nil, err
	}
	return modelList, nil
}

// ListWithActiveChannelConfigsByEndpointType 查询指定端点类型的统一模型列表
func (r *ModelRepository) ListWithActiveChannelConfigsByEndpointType(ctx context.Context, endpointType string) ([]models.Model, error) {
	var modelList []models.Model
	err := r.db.WithContext(ctx).
		Distinct("models.*").
		Table("models").
		Joins("INNER JOIN channel_model_configs ON channel_model_configs.model = models.name").
		Joins("INNER JOIN channel_model_config_endpoint_types ON channel_model_config_endpoint_types.channel_model_config_id = channel_model_configs.id").
		Joins("INNER JOIN channels ON channel_model_configs.channel_id = channels.id").
		Where("channel_model_configs.status = ?", "active").
		Where("channels.status = ?", "active").
		Where("channel_model_config_endpoint_types.endpoint_type = ?", endpointType).
		Order("models.created_at DESC").
		Find(&modelList).Error
	if err != nil {
		return nil, err
	}
	return modelList, nil
}

// Update 更新统一模型
func (r *ModelRepository) Update(ctx context.Context, model *models.Model) error {
	return r.db.WithContext(ctx).Save(model).Error
}

// UpdateWithRename 更新统一模型并把名称变更级联到渠道模型配置与令牌白名单。
//
// 渠道模型配置与令牌白名单均按模型名引用统一模型，改名不级联会导致路由失效。
func (r *ModelRepository) UpdateWithRename(ctx context.Context, model *models.Model, oldName string) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(model).Error; err != nil {
			return err
		}
		if oldName == "" || oldName == model.Name {
			return nil
		}
		if err := tx.Model(&models.ChannelModelConfig{}).Where("model = ?", oldName).Update("model", model.Name).Error; err != nil {
			return err
		}
		var tokens []models.AccessToken
		if err := tx.Select("id", "allowed_models").Where("allowed_models LIKE ?", "%"+oldName+"%").Find(&tokens).Error; err != nil {
			return err
		}
		for _, token := range tokens {
			changed := false
			renamed := make(models.AllowedModels, 0, len(token.AllowedModels))
			for _, name := range token.AllowedModels {
				if name == oldName {
					name = model.Name
					changed = true
				}
				renamed = append(renamed, name)
			}
			if !changed {
				continue
			}
			if err := tx.Model(&models.AccessToken{}).Where("id = ?", token.ID).Update("allowed_models", renamed).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && oldName != "" && oldName != model.Name {
		touchRouteDataVersion()
	}
	return err
}

// Delete 删除统一模型
func (r *ModelRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&models.Model{}, id).Error
}

// ExistsByName 检查名称是否存在
func (r *ModelRepository) ExistsByName(ctx context.Context, name string, excludeID ...uint) (bool, error) {
	var count int64
	query := r.db.WithContext(ctx).Model(&models.Model{}).Where("name = ?", name)

	if len(excludeID) > 0 && excludeID[0] > 0 {
		query = query.Where("id != ?", excludeID[0])
	}

	err := query.Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}
