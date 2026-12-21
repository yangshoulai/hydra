package repository

import (
	"context"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/gorm"
)

// CircuitEventRepository 熔断事件仓储
type CircuitEventRepository struct {
	db *gorm.DB
}

// NewCircuitEventRepository 创建熔断事件仓储
func NewCircuitEventRepository(db *gorm.DB) *CircuitEventRepository {
	return &CircuitEventRepository{db: db}
}

// CircuitEventFilter 熔断事件查询条件
type CircuitEventFilter struct {
	Page      int
	PageSize  int
	Kind      string
	TargetID  uint
	ChannelID uint
	Event     string
	StartedAt *time.Time
	EndAt     *time.Time
}

// Create 写入事件
func (r *CircuitEventRepository) Create(ctx context.Context, event *models.CircuitEvent) error {
	return r.db.WithContext(ctx).Create(event).Error
}

// List 分页查询事件（按时间倒序）
func (r *CircuitEventRepository) List(ctx context.Context, filter CircuitEventFilter) ([]models.CircuitEvent, int64, error) {
	query := r.db.WithContext(ctx).Model(&models.CircuitEvent{})
	if filter.Kind != "" {
		query = query.Where("kind = ?", filter.Kind)
	}
	if filter.TargetID != 0 {
		query = query.Where("target_id = ?", filter.TargetID)
	}
	if filter.ChannelID != 0 {
		query = query.Where("channel_id = ?", filter.ChannelID)
	}
	if filter.Event != "" {
		query = query.Where("event = ?", filter.Event)
	}
	if filter.StartedAt != nil {
		query = query.Where("created_at >= ?", *filter.StartedAt)
	}
	if filter.EndAt != nil {
		query = query.Where("created_at <= ?", *filter.EndAt)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, pageSize := normalizePage(filter.Page, filter.PageSize)
	var events []models.CircuitEvent
	err := query.Order("created_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&events).Error
	return events, total, err
}

// DeleteOlderThan 清理过期事件
func (r *CircuitEventRepository) DeleteOlderThan(ctx context.Context, before time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Where("created_at < ?", before).Delete(&models.CircuitEvent{})
	return res.RowsAffected, res.Error
}

func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize
}
