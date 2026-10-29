package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ModelCatalogRepository 模型库仓储
type ModelCatalogRepository struct {
	db *gorm.DB
}

// NewModelCatalogRepository 创建模型库仓储
func NewModelCatalogRepository(db *gorm.DB) *ModelCatalogRepository {
	return &ModelCatalogRepository{db: db}
}

// ReplaceAll 以一次事务整体替换模型库内容，返回被移除的条目数
func (r *ModelCatalogRepository) ReplaceAll(ctx context.Context, entries []models.ModelCatalogEntry, syncedAt time.Time) (int64, error) {
	var removed int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(entries) > 0 {
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(entries, 200).Error; err != nil {
				return err
			}
		}
		result := tx.Where("synced_at < ?", syncedAt).Delete(&models.ModelCatalogEntry{})
		removed = result.RowsAffected
		return result.Error
	})
	return removed, err
}

// FindByID 根据规范 ID 查询条目
func (r *ModelCatalogRepository) FindByID(ctx context.Context, id string) (*models.ModelCatalogEntry, error) {
	var entry models.ModelCatalogEntry
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&entry).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &entry, nil
}

// FindByIDs 批量查询条目
func (r *ModelCatalogRepository) FindByIDs(ctx context.Context, ids []string) ([]models.ModelCatalogEntry, error) {
	var entries []models.ModelCatalogEntry
	if len(ids) == 0 {
		return entries, nil
	}
	err := r.db.WithContext(ctx).Where("id IN ?", ids).Find(&entries).Error
	return entries, err
}

// All 查询全部条目
func (r *ModelCatalogRepository) All(ctx context.Context) ([]models.ModelCatalogEntry, error) {
	var entries []models.ModelCatalogEntry
	err := r.db.WithContext(ctx).Find(&entries).Error
	return entries, err
}

// CatalogFilter 模型库过滤条件
type CatalogFilter struct {
	Keyword           string
	Vendor            string
	Capability        string
	IncludeDeprecated bool
}

// List 分页查询模型库
func (r *ModelCatalogRepository) List(ctx context.Context, offset, limit int, filter CatalogFilter) ([]models.ModelCatalogEntry, int64, error) {
	query := r.db.WithContext(ctx).Model(&models.ModelCatalogEntry{})
	if keyword := strings.ToLower(strings.TrimSpace(filter.Keyword)); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("LOWER(id) LIKE ? OR LOWER(display_name) LIKE ? OR LOWER(family) LIKE ?", like, like, like)
	}
	if filter.Vendor != "" {
		query = query.Where("vendor = ?", filter.Vendor)
	}
	if cond := capabilityCondition(filter.Capability); cond != "" {
		query = query.Where(cond)
	}
	if !filter.IncludeDeprecated {
		query = query.Where("status <> ?", "deprecated")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if limit > 0 {
		query = query.Offset(offset).Limit(limit)
	}
	var entries []models.ModelCatalogEntry
	err := query.Order("release_date DESC, id ASC").Find(&entries).Error
	return entries, total, err
}

// CatalogVendor 模型库厂商
type CatalogVendor struct {
	Vendor     string `json:"vendor"`
	VendorName string `json:"vendor_name"`
	Count      int64  `json:"count"`
}

// Vendors 统计模型库中的厂商
func (r *ModelCatalogRepository) Vendors(ctx context.Context) ([]CatalogVendor, error) {
	var rows []CatalogVendor
	err := r.db.WithContext(ctx).
		Model(&models.ModelCatalogEntry{}).
		Select("vendor, MAX(vendor_name) AS vendor_name, COUNT(*) AS count").
		Group("vendor").
		Order("count DESC, vendor ASC").
		Scan(&rows).Error
	return rows, err
}

// Summary 统计条目总数与最近同步时间
func (r *ModelCatalogRepository) Summary(ctx context.Context) (int64, *time.Time, error) {
	var total int64
	if err := r.db.WithContext(ctx).Model(&models.ModelCatalogEntry{}).Count(&total).Error; err != nil {
		return 0, nil, err
	}
	if total == 0 {
		return 0, nil, nil
	}
	var latest models.ModelCatalogEntry
	if err := r.db.WithContext(ctx).Select("synced_at").Order("synced_at DESC").First(&latest).Error; err != nil {
		return total, nil, err
	}
	return total, &latest.SyncedAt, nil
}
