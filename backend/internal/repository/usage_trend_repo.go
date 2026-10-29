package repository

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type ModelUsageDay struct {
	StartAtMS               int64 `json:"start_at_ms"`
	EndAtMS                 int64 `json:"end_at_ms"`
	InputKnownRequests      int   `json:"input_known_requests"`
	OutputKnownRequests     int   `json:"output_known_requests"`
	TotalKnownRequests      int   `json:"total_known_requests"`
	CacheReadKnownRequests  int   `json:"cache_read_known_requests"`
	CacheWriteKnownRequests int   `json:"cache_write_known_requests"`
	ReasoningKnownRequests  int   `json:"reasoning_known_requests"`

	Date             string `json:"date"`
	Model            string `json:"model"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	ReasoningTokens  int64  `json:"reasoning_tokens"`
	Requests         int    `json:"requests"`
	UnknownRequests  int    `json:"unknown_requests"`
	LegacyRequests   int    `json:"legacy_requests"`
	// CostUSD 已知费用之和（美元），CostKnownRequests 为参与计费的请求数
	CostUSD           float64 `json:"cost_usd"`
	CostKnownRequests int     `json:"cost_known_requests"`
}

// CostSummary 时间窗口内的费用汇总（含重试尝试）
type CostSummary struct {
	CostUSD         float64 `json:"cost_usd"`
	KnownAttempts   int64   `json:"known_attempts"`
	UnknownAttempts int64   `json:"unknown_attempts"`
	KnownRequests   int64   `json:"known_requests"`
}

// SumUsageCost 汇总指定时间之后所有上游尝试的估算费用
func (r *RequestLogRepository) SumUsageCost(ctx context.Context, since time.Time) (*CostSummary, error) {
	var summary CostSummary
	err := r.db.WithContext(ctx).Raw(`SELECT
 COALESCE(SUM(cost_usd), 0) AS cost_usd,
 COUNT(cost_usd) AS known_attempts,
 COALESCE(SUM(CASE WHEN cost_usd IS NULL THEN 1 ELSE 0 END), 0) AS unknown_attempts,
 COUNT(DISTINCT CASE WHEN cost_usd IS NOT NULL THEN trace_id END) AS known_requests
 FROM request_usage_records WHERE created_at >= ?`, since).Scan(&summary).Error
	if err != nil {
		return nil, err
	}
	return &summary, nil
}

// AggregateUsageDays 按调用发生的本地自然日聚合所有上游尝试，兼容没有新明细的旧日志。
func (r *RequestLogRepository) AggregateUsageDays(ctx context.Context, starts []time.Time) ([]ModelUsageDay, *time.Time, error) {
	if len(starts) < 2 {
		return nil, nil, nil
	}
	var branches []string
	args := make([]any, 0, len(starts)*3)
	for i := 0; i < len(starts)-1; i++ {
		branches = append(branches, "WHEN julianday(created_at) >= julianday(?) AND julianday(created_at) < julianday(?) THEN ?")
		args = append(args, starts[i].Format(time.RFC3339Nano), starts[i+1].Format(time.RFC3339Nano), starts[i].Format("2006-01-02"))
	}
	dayExpr := "CASE " + strings.Join(branches, " ") + " END"
	query := fmt.Sprintf(`SELECT %s AS date, model,
 COALESCE(SUM(CASE WHEN status <> 'invalid' THEN input_tokens ELSE 0 END),0) AS input_tokens,
 COALESCE(SUM(CASE WHEN status <> 'invalid' THEN output_tokens ELSE 0 END),0) AS output_tokens,
 COALESCE(SUM(CASE WHEN status <> 'invalid' THEN cache_read_input_tokens ELSE 0 END),0) AS cache_read_tokens,
 COALESCE(SUM(CASE WHEN status <> 'invalid' THEN cache_write_input_tokens ELSE 0 END),0) AS cache_write_tokens,
 COALESCE(SUM(CASE WHEN status <> 'invalid' THEN reasoning_output_tokens ELSE 0 END),0) AS reasoning_tokens,
 COUNT(DISTINCT trace_id) AS requests,
 COUNT(DISTINCT CASE WHEN status <> 'invalid' AND input_tokens IS NOT NULL THEN trace_id END) AS input_known_requests,
 COUNT(DISTINCT CASE WHEN status <> 'invalid' AND output_tokens IS NOT NULL THEN trace_id END) AS output_known_requests,
 COUNT(DISTINCT CASE WHEN status <> 'invalid' AND input_tokens IS NOT NULL AND output_tokens IS NOT NULL THEN trace_id END) AS total_known_requests,
 COUNT(DISTINCT CASE WHEN status <> 'invalid' AND cache_read_input_tokens IS NOT NULL THEN trace_id END) AS cache_read_known_requests,
 COUNT(DISTINCT CASE WHEN status <> 'invalid' AND cache_write_input_tokens IS NOT NULL THEN trace_id END) AS cache_write_known_requests,
 COUNT(DISTINCT CASE WHEN status <> 'invalid' AND reasoning_output_tokens IS NOT NULL THEN trace_id END) AS reasoning_known_requests,
 COUNT(DISTINCT CASE WHEN status IN ('missing','partial','invalid') THEN trace_id END) AS unknown_requests,
 COUNT(DISTINCT CASE WHEN status = 'legacy_unknown' THEN trace_id END) AS legacy_requests,
 COALESCE(SUM(cost_usd),0) AS cost_usd,
 COUNT(DISTINCT CASE WHEN cost_usd IS NOT NULL THEN trace_id END) AS cost_known_requests
 FROM (
 SELECT created_at,model,trace_id,input_tokens,output_tokens,cache_read_input_tokens,cache_write_input_tokens,reasoning_output_tokens,status,cost_usd FROM request_usage_records
 WHERE created_at >= ? AND created_at < ?
 UNION ALL
 SELECT created_at,model,trace_id,prompt_tokens AS input_tokens,completion_tokens AS output_tokens,NULL,NULL,NULL,'legacy_unknown' AS status,NULL AS cost_usd FROM request_logs l
 WHERE created_at >= ? AND created_at < ? AND (usage IS NULL OR usage = 'null') AND processing_status <> 'pending'
 AND NOT EXISTS (SELECT 1 FROM request_usage_records u WHERE u.trace_id = l.trace_id)
 ) WHERE model <> '' GROUP BY date,model HAVING date IS NOT NULL ORDER BY date,model`, dayExpr)
	// 时间列保留历史偏移；先用索引扩大一天筛选，再按真实时间分桶。
	from, to := starts[0].UTC().Add(-24*time.Hour), starts[len(starts)-1].UTC().Add(24*time.Hour)
	args = append(args, from, to, from, to)
	var rows []ModelUsageDay
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	var earliest struct{ CreatedAt *time.Time }
	if err := r.db.WithContext(ctx).Raw("SELECT created_at FROM (SELECT created_at FROM request_logs UNION ALL SELECT created_at FROM request_usage_records) ORDER BY julianday(created_at) LIMIT 1").Scan(&earliest).Error; err != nil {
		return nil, nil, err
	}
	return rows, earliest.CreatedAt, nil
}
