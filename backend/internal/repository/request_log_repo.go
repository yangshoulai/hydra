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

// RequestLogRepository 请求日志仓储
type RequestLogRepository struct {
	db *gorm.DB
}

// NewRequestLogRepository 创建请求日志仓储
func NewRequestLogRepository(db *gorm.DB) *RequestLogRepository {
	return &RequestLogRepository{db: db}
}

// RequestLogFilter 请求日志查询条件
type RequestLogFilter struct {
	Page     int
	PageSize int

	StartedAt *time.Time
	EndAt     *time.Time

	ReasoningEffort string
	IsStream        *bool
	FailureStage    string
	MinDurationMS   int64
	MinFirstMS      int64 // 首字延迟下限
	FailureType     string
	FailureScope    string
	StatusCode      int
	Model           string
	ChannelID       uint
	AccessTokenID   uint
	EndpointType    string
	// Status: success / failed / pending / cancelled / interrupted，空为全部
	Status string
	// Converted 为 true 时只看经过协议转换的请求，false 时只看直通请求
	Converted *bool
	HasRetry  *bool
	TraceID   string // 前缀匹配
	ClientIP  string // 前缀匹配
	SortBy    string // created_at / duration_ms
	SortOrder string // asc / desc
}

// RequestLogFull 请求日志详情聚合
type RequestLogFull struct {
	Log              *models.RequestLog          `json:"log"`
	Detail           *models.RequestLogDetail    `json:"detail"`
	Attempts         []*models.RequestLogAttempt `json:"attempts"`
	HasClientLogFile bool                        `json:"has_client_log_file"`
	HasRequestBody   bool                        `json:"has_request_body"`
}

// RequestLogSummary 请求日志聚合总览
type RequestLogSummary struct {
	TotalRequests         int   `json:"total_requests"`
	SuccessRequests       int   `json:"success_requests"`
	FailedRequests        int   `json:"failed_requests"`
	PendingRequests       int   `json:"pending_requests"`
	CancelledRequests     int   `json:"cancelled_requests"`
	InterruptedRequests   int   `json:"interrupted_requests"`
	TotalPromptTokens     int64 `json:"total_prompt_tokens"`
	TotalCompletionTokens int64 `json:"total_completion_tokens"`
}

// RequestLogMinuteAggregate 请求日志按分钟聚合
type RequestLogMinuteAggregate struct {
	MinuteUnix      int64 `json:"minute_unix"`
	TotalRequests   int   `json:"total_requests"`
	SuccessRequests int   `json:"success_requests"`
	FailedRequests  int   `json:"failed_requests"`
}

// RequestLogChannelAggregate 请求日志按渠道聚合
type RequestLogChannelAggregate struct {
	ChannelID        uint   `json:"channel_id"`
	ChannelName      string `json:"channel_name"`
	TotalRequests    int    `json:"total_requests"`
	SuccessRequests  int    `json:"success_requests"`
	FailedRequests   int    `json:"failed_requests"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
}

// RequestLogModelAggregate 请求日志按模型聚合
type RequestLogModelAggregate struct {
	ModelName       string `json:"model_name"`
	TotalRequests   int    `json:"total_requests"`
	SuccessRequests int    `json:"success_requests"`
	FailedRequests  int    `json:"failed_requests"`
}

// CreateWithTx 在单一事务内写入主表 + 客户端详情 + 上游尝试明细。
// detail 为 nil 时跳过客户端请求/响应详情；attempts 为空时跳过上游尝试明细。
func (r *RequestLogRepository) CreateWithTx(
	ctx context.Context,
	log *models.RequestLog,
	detail *models.RequestLogDetail,
	attempts []*models.RequestLogAttempt,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(log).Error; err != nil {
			return err
		}
		if detail != nil {
			if err := tx.Create(detail).Error; err != nil {
				return err
			}
		}
		if len(attempts) > 0 {
			if err := tx.Create(&attempts).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// CreatePending 在请求处理前同步保存主记录和已知的客户端请求头。
func (r *RequestLogRepository) CreatePending(ctx context.Context, log *models.RequestLog, detail *models.RequestLogDetail) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(log).Error; err != nil {
			return err
		}
		if detail != nil {
			return tx.Create(detail).Error
		}
		return nil
	})
}

// UpdatePendingMetadata 在正文解析后补充元信息，仍保持 Pending 状态。
func (r *RequestLogRepository) UpdatePendingMetadata(ctx context.Context, log *models.RequestLog) error {
	return r.db.WithContext(ctx).Model(&models.RequestLog{}).
		Where("trace_id = ? AND processing_status = ?", log.TraceID, "pending").
		Updates(map[string]any{"model": log.Model, "is_stream": log.IsStream,
			"reasoning_effort": log.ReasoningEffort, "session_hash": log.SessionHash,
			"session_source": log.SessionSource, "session_status": log.SessionStatus,
			"session_reason": log.SessionReason}).Error
}

// CompleteWithTx 更新初始记录并写入头信息和尝试信息。
func (r *RequestLogRepository) CompleteWithTx(ctx context.Context, log *models.RequestLog, detail *models.RequestLogDetail, attempts []*models.RequestLogAttempt) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.RequestLog{}).Where("trace_id = ? AND processing_status = ?", log.TraceID, "pending").
			Select("*").Omit("id", "created_at").Updates(log)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var existing models.RequestLog
			if err := tx.Where("trace_id = ?", log.TraceID).First(&existing).Error; err != nil {
				return err
			}
			if existing.ProcessingStatus == "completed" {
				return nil
			}
			return gorm.ErrRecordNotFound
		}
		if detail != nil {
			if err := tx.Save(detail).Error; err != nil {
				return err
			}
		}
		if len(attempts) > 0 {
			return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&attempts).Error
		}
		return nil
	})
}

// MarkInterrupted 将异常退出后遗留的处理中记录标记为中断。
func (r *RequestLogRepository) MarkInterrupted(ctx context.Context) error {
	return r.db.WithContext(ctx).Model(&models.RequestLog{}).
		Where("processing_status = ?", "pending").Updates(map[string]any{
		"processing_status": "interrupted",
		"error_message":     "服务在请求完成前中断",
	}).Error
}

// List 分页查询请求日志主表
func (r *RequestLogRepository) List(ctx context.Context, filter *RequestLogFilter) ([]*models.RequestLog, int64, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 500 {
		pageSize = 500
	}

	q := r.db.WithContext(ctx).Model(&models.RequestLog{})

	if filter.StartedAt != nil {
		q = q.Where("created_at >= ?", *filter.StartedAt)
	}
	if filter.EndAt != nil {
		q = q.Where("created_at < ?", *filter.EndAt)
	}
	if filter.ReasoningEffort != "" {
		q = q.Where("reasoning_effort = ?", filter.ReasoningEffort)
	}
	if filter.IsStream != nil {
		q = q.Where("is_stream = ?", *filter.IsStream)
	}
	if filter.FailureStage != "" {
		q = q.Where("failure_stage = ?", filter.FailureStage)
	}
	if filter.MinDurationMS > 0 {
		q = q.Where("duration_ms >= ?", filter.MinDurationMS)
	}
	if filter.MinFirstMS > 0 {
		q = q.Where("first_content_ms >= ?", filter.MinFirstMS)
	}
	if filter.FailureType != "" {
		q = q.Where("failure_type = ?", filter.FailureType)
	}
	if filter.FailureScope != "" {
		q = q.Where("failure_scope = ?", filter.FailureScope)
	}
	if filter.StatusCode > 0 {
		q = q.Where("status_code = ?", filter.StatusCode)
	}
	if filter.Model != "" {
		q = q.Where("model = ?", filter.Model)
	}
	if filter.ChannelID != 0 {
		// 包含中途调用过该渠道、最终由其他渠道完成的请求，便于排查渠道故障
		q = q.Where("(final_channel_id = ? OR trace_id IN (?))", filter.ChannelID,
			r.db.Model(&models.RequestLogAttempt{}).Select("trace_id").Where("channel_id = ?", filter.ChannelID))
	}
	if filter.AccessTokenID != 0 {
		q = q.Where("access_token_id = ?", filter.AccessTokenID)
	}
	if filter.EndpointType != "" {
		q = q.Where("endpoint_type = ?", filter.EndpointType)
	}
	switch strings.ToLower(filter.Status) {
	case "success":
		q = q.Where("processing_status = ? AND success = ?", "completed", true)
	case "failed":
		// 客户端主动取消与服务中断不是上游失败，单独筛选
		q = q.Where(failedCondition)
	case "pending":
		q = q.Where("processing_status = ?", "pending")
	case "cancelled":
		q = q.Where("(failure_stage = 'client_cancelled' OR status_code = 499)")
	case "interrupted":
		q = q.Where("processing_status = ?", "interrupted")
	}
	if filter.Converted != nil {
		if *filter.Converted {
			q = q.Where("upstream_endpoint_type <> '' AND upstream_endpoint_type <> endpoint_type")
		} else {
			q = q.Where("upstream_endpoint_type = '' OR upstream_endpoint_type IS NULL OR upstream_endpoint_type = endpoint_type")
		}
	}
	if filter.HasRetry != nil {
		if *filter.HasRetry {
			q = q.Where("retry_count > 0")
		} else {
			q = q.Where("retry_count = 0")
		}
	}
	if filter.TraceID != "" {
		q = q.Where("trace_id LIKE ?", filter.TraceID+"%")
	}
	if filter.ClientIP != "" {
		q = q.Where("client_ip LIKE ?", filter.ClientIP+"%")
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// created_at 的精度不足以区分同一时间窗口内到达的请求，必须追加自增 ID
	// 作为稳定的次级排序，否则 SQLite 可能把最新记录排到当前页之后。
	orderBy := "created_at DESC, id DESC"
	if filter.SortBy != "" {
		col := "created_at"
		switch strings.ToLower(filter.SortBy) {
		case "duration_ms":
			col = "duration_ms"
		case "first_content_ms":
			col = "first_content_ms"
		case "created_at":
			col = "created_at"
		}
		direction := "DESC"
		if strings.ToLower(filter.SortOrder) == "asc" {
			direction = "ASC"
		}
		secondaryDirection := "DESC"
		if direction == "ASC" {
			secondaryDirection = "ASC"
		}
		orderBy = col + " " + direction + ", id " + secondaryDirection
	}

	var items []*models.RequestLog
	if err := q.Order(orderBy).
		Limit(pageSize).
		Offset((page - 1) * pageSize).
		Find(&items).Error; err != nil {
		return nil, 0, err
	}

	return items, total, nil
}

// GetFull 按 trace_id 获取完整日志（主 + 详情 + 尝试明细）
// 主记录不存在时返回 (nil, gorm.ErrRecordNotFound) 由调用方决定是否转 404。
func (r *RequestLogRepository) GetFull(ctx context.Context, traceID string) (*RequestLogFull, error) {
	var log models.RequestLog
	if err := r.db.WithContext(ctx).Where("trace_id = ?", traceID).First(&log).Error; err != nil {
		return nil, err
	}

	full := &RequestLogFull{Log: &log}

	var detail models.RequestLogDetail
	if err := r.db.WithContext(ctx).Where("trace_id = ?", traceID).First(&detail).Error; err == nil {
		full.Detail = &detail
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	attempts := make([]*models.RequestLogAttempt, 0)
	if err := r.db.WithContext(ctx).
		Where("trace_id = ?", traceID).
		Order("attempt_num ASC").
		Find(&attempts).Error; err != nil {
		return nil, err
	}
	full.Attempts = attempts

	return full, nil
}

// failedCondition 计入失败的请求：已完成、未成功，且不是客户端主动取消。
// 取消与服务中断单独统计，不拉低渠道和模型的成功率。
const failedCondition = `processing_status = 'completed' AND success = 0 AND COALESCE(failure_stage, '') <> 'client_cancelled' AND status_code <> 499`

// AggregateSummary 获取指定时间之后的请求日志总览聚合
func (r *RequestLogRepository) AggregateSummary(ctx context.Context, since time.Time) (*RequestLogSummary, error) {
	var summary RequestLogSummary
	err := r.db.WithContext(ctx).
		Model(&models.RequestLog{}).
		Select(`
			COUNT(*) AS total_requests,
 COALESCE(SUM(CASE WHEN processing_status = 'pending' THEN 1 ELSE 0 END),0) AS pending_requests,
 COALESCE(SUM(CASE WHEN failure_stage = 'client_cancelled' OR status_code = 499 THEN 1 ELSE 0 END),0) AS cancelled_requests,
 COALESCE(SUM(CASE WHEN processing_status = 'interrupted' THEN 1 ELSE 0 END),0) AS interrupted_requests,
			COALESCE(SUM(CASE WHEN success = 1 THEN 1 ELSE 0 END), 0) AS success_requests,
			COALESCE(SUM(CASE WHEN `+failedCondition+` THEN 1 ELSE 0 END), 0) AS failed_requests,
			COALESCE(SUM(prompt_tokens), 0) AS total_prompt_tokens,
			COALESCE(SUM(completion_tokens), 0) AS total_completion_tokens
		`).
		Where("created_at >= ?", since).
		Scan(&summary).Error
	if err != nil {
		return nil, err
	}
	return &summary, nil
}

// AggregateQPSByMinute 获取指定时间之后按分钟聚合的请求日志
func (r *RequestLogRepository) AggregateQPSByMinute(ctx context.Context, since time.Time) ([]RequestLogMinuteAggregate, error) {
	var rows []RequestLogMinuteAggregate
	err := r.db.WithContext(ctx).
		Model(&models.RequestLog{}).
		Select(`
			CAST(strftime('%s', created_at) AS INTEGER) / 60 AS minute_unix,
			COUNT(*) AS total_requests,
			COALESCE(SUM(CASE WHEN success = 1 THEN 1 ELSE 0 END), 0) AS success_requests,
			COALESCE(SUM(CASE WHEN `+failedCondition+` THEN 1 ELSE 0 END), 0) AS failed_requests
		`).
		Where("created_at >= ?", since).
		Group("minute_unix").
		Order("minute_unix ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// AggregateByChannel 获取指定时间之后按渠道聚合的请求日志
func (r *RequestLogRepository) AggregateByChannel(ctx context.Context, since time.Time) ([]RequestLogChannelAggregate, error) {
	var rows []RequestLogChannelAggregate
	err := r.db.WithContext(ctx).
		Model(&models.RequestLog{}).
		Select(`
			final_channel_id AS channel_id,
			MAX(final_channel_name) AS channel_name,
			COUNT(*) AS total_requests,
			COALESCE(SUM(CASE WHEN success = 1 THEN 1 ELSE 0 END), 0) AS success_requests,
			COALESCE(SUM(CASE WHEN `+failedCondition+` THEN 1 ELSE 0 END), 0) AS failed_requests,
			COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens,
			COALESCE(SUM(completion_tokens), 0) AS completion_tokens
		`).
		Where("created_at >= ?", since).
		Where("final_channel_id > 0").
		Group("final_channel_id").
		Order("total_requests DESC, channel_id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// AggregateByModel 获取指定时间之后按模型聚合的请求日志
func (r *RequestLogRepository) AggregateByModel(ctx context.Context, since time.Time) ([]RequestLogModelAggregate, error) {
	var rows []RequestLogModelAggregate
	err := r.db.WithContext(ctx).
		Model(&models.RequestLog{}).
		Select(`
			model AS model_name,
			COUNT(*) AS total_requests,
			COALESCE(SUM(CASE WHEN success = 1 THEN 1 ELSE 0 END), 0) AS success_requests,
			COALESCE(SUM(CASE WHEN `+failedCondition+` THEN 1 ELSE 0 END), 0) AS failed_requests
		`).
		Where("created_at >= ?", since).
		Where("model <> ''").
		Group("model").
		Order("total_requests DESC, model_name ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// DeleteByIDs 按主键批量删除请求日志，并同步删除关联的 detail / attempts。
// 返回删除的主记录条数。
func (r *RequestLogRepository) DeleteByIDs(ctx context.Context, ids []uint) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	return r.deleteWhere(ctx, "processing_status <> ? AND id IN ?", "pending", ids)
}

// DeleteAll 删除所有已完成或已中断的请求日志，并返回待清理的 Trace ID。
func (r *RequestLogRepository) DeleteAll(ctx context.Context) ([]string, int64, error) {
	// 删除期间可能有请求完成，用 ID 上界保证返回的 Trace ID 与实际删除的记录一致
	var maxID uint
	if err := r.db.WithContext(ctx).Model(&models.RequestLog{}).Select("COALESCE(MAX(id), 0)").Scan(&maxID).Error; err != nil {
		return nil, 0, err
	}
	pending, err := r.PendingTraceIDs(ctx)
	if err != nil {
		return nil, 0, err
	}
	isPending := make(map[string]bool, len(pending))
	for _, id := range pending {
		isPending[id] = true
	}
	var all, traceIDs []string
	if err := r.db.WithContext(ctx).Model(&models.RequestLog{}).Where("id <= ?", maxID).Pluck("trace_id", &all).Error; err != nil {
		return nil, 0, err
	}
	for _, id := range all {
		if !isPending[id] {
			traceIDs = append(traceIDs, id)
		}
	}
	deleted, err := r.deleteWhere(ctx, "processing_status <> ? AND id <= ?", "pending", maxID)
	if err != nil {
		return nil, 0, err
	}
	return traceIDs, deleted, nil
}

// deleteWhere 在一个事务内删除符合条件的日志及其详情、尝试记录。
// 关联表使用子查询，避免数据量大时超出 SQLite 的绑定变量上限。
func (r *RequestLogRepository) deleteWhere(ctx context.Context, condition string, args ...any) (int64, error) {
	var deleted int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		target := func() *gorm.DB {
			return tx.Model(&models.RequestLog{}).Select("trace_id").Where(condition, args...)
		}
		if err := tx.Where("trace_id IN (?)", target()).Delete(&models.RequestLogAttempt{}).Error; err != nil {
			return err
		}
		if err := tx.Where("trace_id IN (?)", target()).Delete(&models.RequestLogDetail{}).Error; err != nil {
			return err
		}
		res := tx.Where(condition, args...).Delete(&models.RequestLog{})
		deleted = res.RowsAffected
		return res.Error
	})
	return deleted, err
}

func (r *RequestLogRepository) TraceIDsByIDs(ctx context.Context, ids []uint) ([]string, error) {
	var traceIDs []string
	err := r.db.WithContext(ctx).Model(&models.RequestLog{}).Where("processing_status <> ?", "pending").Where("id IN ?", ids).Pluck("trace_id", &traceIDs).Error
	return traceIDs, err
}

func (r *RequestLogRepository) PendingTraceIDs(ctx context.Context) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Model(&models.RequestLog{}).Where("processing_status = ?", "pending").Pluck("trace_id", &ids).Error
	return ids, err
}

// DeleteOlderThan 删除 created_at 早于指定时间的所有日志（包含三张表）
// 返回删除的主记录条数。
func (r *RequestLogRepository) DeleteOlderThan(ctx context.Context, before time.Time) (int64, error) {
	return r.deleteWhere(ctx, "created_at < ? AND processing_status <> ?", before, "pending")
}
