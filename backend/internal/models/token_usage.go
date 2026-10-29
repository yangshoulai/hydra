package models

import (
	"github.com/yangshoulai/hydra/internal/endpoint"
	"time"
)

type TokenUsage = endpoint.TokenUsage

// RequestUsageRecord 独立于短期请求日志保存，不与请求日志级联删除。
type RequestUsageRecord struct {
	ID              uint       `gorm:"primarykey" json:"id"`
	TraceID         string     `gorm:"uniqueIndex:idx_usage_attempt,priority:1;size:64" json:"trace_id"`
	AttemptNum      int        `gorm:"uniqueIndex:idx_usage_attempt,priority:2" json:"attempt_num"`
	CreatedAt       time.Time  `gorm:"index:idx_usage_model_time,priority:2;index" json:"created_at"`
	CompletedAt     time.Time  `json:"completed_at"`
	AccessTokenID   uint       `gorm:"index" json:"access_token_id"`
	AccessTokenName string     `json:"access_token_name"`
	ChannelID       uint       `gorm:"index" json:"channel_id"`
	ChannelName     string     `json:"channel_name"`
	KeyID           uint       `gorm:"index" json:"key_id"`
	ModelConfigID   uint       `json:"model_config_id"`
	Model           string     `gorm:"index:idx_usage_model_time,priority:1" json:"model"`
	RequestModel    string     `json:"request_model"`
	ResponseModel   string     `json:"response_model"`
	ServiceTier     string     `json:"service_tier"`
	Success         bool       `json:"success"`
	StatusCode      int        `json:"status_code"`
	FailureStage    string     `json:"failure_stage"`
	Usage           TokenUsage `gorm:"embedded" json:"usage"`
	// CostUSD 按写入时的模型价格估算的费用（美元），价格或用量未知时为空
	CostUSD *float64 `gorm:"column:cost_usd" json:"cost_usd"`
}
