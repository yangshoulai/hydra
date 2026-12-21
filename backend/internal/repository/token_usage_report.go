package repository

import (
	"context"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
)

// TokenUsageDay 令牌按日用量
type TokenUsageDay struct {
	Date         string  `json:"date"`
	Requests     int64   `json:"requests"`
	Failed       int64   `json:"failed"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

// TokenUsageModel 令牌按模型用量
type TokenUsageModel struct {
	Model        string  `json:"model"`
	Requests     int64   `json:"requests"`
	Failed       int64   `json:"failed"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

// TokenUsageReport 单个令牌的用量报表
type TokenUsageReport struct {
	Daily        []TokenUsageDay      `json:"daily"`
	ByModel      []TokenUsageModel    `json:"by_model"`
	RecentErrors []*models.RequestLog `json:"recent_errors"`
}

// BuildTokenUsageReport 汇总令牌在 since 之后的用量（按服务器本地日期分组，含重试尝试的费用）。
func (r *RequestLogRepository) BuildTokenUsageReport(ctx context.Context, tokenID uint, since time.Time) (*TokenUsageReport, error) {
	report := &TokenUsageReport{Daily: []TokenUsageDay{}, ByModel: []TokenUsageModel{}, RecentErrors: []*models.RequestLog{}}
	db := r.db.WithContext(ctx)
	if err := db.Raw(`SELECT date(created_at, 'localtime') AS date,
 COUNT(DISTINCT trace_id) AS requests,
 COUNT(DISTINCT CASE WHEN success = 0 THEN trace_id END) AS failed,
 COALESCE(SUM(input_tokens),0) AS input_tokens,
 COALESCE(SUM(output_tokens),0) AS output_tokens,
 COALESCE(SUM(cost_usd),0) AS cost_usd
 FROM request_usage_records WHERE access_token_id = ? AND created_at >= ?
 GROUP BY date ORDER BY date`, tokenID, since).Scan(&report.Daily).Error; err != nil {
		return nil, err
	}
	if err := db.Raw(`SELECT model,
 COUNT(DISTINCT trace_id) AS requests,
 COUNT(DISTINCT CASE WHEN success = 0 THEN trace_id END) AS failed,
 COALESCE(SUM(input_tokens),0) AS input_tokens,
 COALESCE(SUM(output_tokens),0) AS output_tokens,
 COALESCE(SUM(cost_usd),0) AS cost_usd
 FROM request_usage_records WHERE access_token_id = ? AND created_at >= ? AND model <> ''
 GROUP BY model ORDER BY cost_usd DESC, requests DESC LIMIT 50`, tokenID, since).Scan(&report.ByModel).Error; err != nil {
		return nil, err
	}
	if err := db.Where("access_token_id = ? AND created_at >= ? AND success = ? AND processing_status <> ?", tokenID, since, false, "pending").
		Order("created_at DESC").Limit(10).Find(&report.RecentErrors).Error; err != nil {
		return nil, err
	}
	return report, nil
}
