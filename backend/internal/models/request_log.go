package models

import "time"

// RequestLog 请求日志主表
//
// 鉴权通过后写入 Pending 记录，请求结束时更新结果。
// 请求头与重试轨迹写入关联表；新请求的正文仅在调试模式下写入文件。
type RequestLog struct {
	ID               uint      `gorm:"primarykey" json:"id"`
	CreatedAt        time.Time `gorm:"index;index:idx_logs_channel_time,priority:2;index:idx_logs_model_time,priority:2;index:idx_logs_token_time,priority:2" json:"created_at"`
	TraceID          string    `gorm:"type:varchar(64);not null;uniqueIndex" json:"trace_id"`
	ProcessingStatus string    `gorm:"type:varchar(20);not null;default:completed;index" json:"processing_status"`
	SessionHash      string    `gorm:"size:64" json:"session_hash"`
	SessionSource    string    `json:"session_source"`
	SessionStatus    string    `json:"session_status"`
	SessionReason    string    `json:"session_reason"`
	ReasoningEffort  string    `gorm:"type:varchar(50)" json:"reasoning_effort"`
	ClientIP         string    `gorm:"type:varchar(64)" json:"client_ip"`
	AccessTokenID    uint      `gorm:"index;index:idx_logs_token_time,priority:1" json:"access_token_id"`
	AccessTokenName  string    `gorm:"type:varchar(100)" json:"access_token_name"`
	Method           string    `gorm:"type:varchar(10)" json:"method"`
	Path             string    `gorm:"type:varchar(500)" json:"path"`
	EndpointType     string    `gorm:"type:varchar(50);index" json:"endpoint_type"`
	// UpstreamEndpointType 最终上游协议；与 EndpointType 不同表示经过协议转换
	UpstreamEndpointType string `gorm:"type:varchar(50)" json:"upstream_endpoint_type"`
	Model                string `gorm:"type:varchar(100);index;index:idx_logs_model_time,priority:1" json:"model"`
	IsStream             bool   `json:"is_stream"`
	StatusCode           int    `gorm:"index" json:"status_code"`
	Success              bool   `gorm:"index" json:"success"`
	FirstContentMS       *int64 `json:"first_content_ms"`
	DurationMS           int64  `json:"duration_ms"`
	RouteAttempts        int    `json:"route_attempts"`
	RetryCount           int    `json:"retry_count"`

	FinalChannelID     uint   `gorm:"index;index:idx_logs_channel_time,priority:1" json:"final_channel_id"`
	FinalChannelName   string `gorm:"type:varchar(100)" json:"final_channel_name"`
	FinalKeyID         uint   `json:"final_key_id"`
	FinalModelConfigID uint   `json:"final_model_config_id"`
	FinalChannelModel  string `gorm:"type:varchar(100)" json:"final_channel_model"`

	Usage            *TokenUsage `gorm:"serializer:json;type:text" json:"usage"`
	PromptTokens     int64       `json:"prompt_tokens"`
	CompletionTokens int64       `json:"completion_tokens"`
	// CostUSD 按最终响应用量与当时模型价格估算的费用（美元），未知时为空
	CostUSD *float64 `gorm:"column:cost_usd" json:"cost_usd"`

	FailureType  string `gorm:"type:varchar(30)" json:"failure_type"`
	FailureScope string `gorm:"type:varchar(30)" json:"failure_scope"`
	FailureStage string `gorm:"type:varchar(50)" json:"failure_stage"`
	ErrorMessage string `gorm:"type:varchar(500)" json:"error_message"`

	// RouteFailure 没有可用路由时各候选的状态，用于解释为何无法（继续）路由
	RouteFailure *RouteTrace `gorm:"serializer:json;type:text" json:"route_failure"`
}

// TableName 指定表名
func (RequestLog) TableName() string {
	return "request_logs"
}

// RequestLogDetail 请求日志 1:1 详情表
//
// 始终保存客户端请求头与最终响应头。历史正文列保留供旧数据展示，
// 新请求不再向这些列写入正文。敏感请求头在入库前脱敏。
type RequestLogDetail struct {
	TraceID   string    `gorm:"type:varchar(64);primaryKey" json:"trace_id"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`

	RequestHeadersJSON string `gorm:"type:text" json:"request_headers_json"`
	RequestBody        string `gorm:"type:text" json:"request_body"`
	RequestBodySize    int64  `json:"request_body_size"`

	ResponseHeadersJSON string `gorm:"type:text" json:"response_headers_json"`
	ResponseBody        string `gorm:"type:text" json:"response_body"`
	ResponseBodySize    int64  `json:"response_body_size"`
}

// TableName 指定表名
func (RequestLogDetail) TableName() string {
	return "request_log_details"
}

// RequestLogAttempt 请求日志 1:N 渠道调用表
//
// 每次上游尝试（路由 → 调用 → 响应）一行。
// 始终保存渠道、模型、状态、耗时与脱敏后的请求/响应头；
// 历史正文列保留供旧数据展示，新请求的正文仅写入调试文件。
type RequestLogAttempt struct {
	ID         uint        `gorm:"primarykey" json:"id"`
	Usage      *TokenUsage `gorm:"serializer:json;type:text" json:"usage"`
	CostUSD    *float64    `gorm:"column:cost_usd" json:"cost_usd"`
	HasLogFile bool        `gorm:"-" json:"has_log_file"`
	CreatedAt  time.Time   `gorm:"index" json:"created_at"`
	TraceID    string      `gorm:"type:varchar(64);not null;uniqueIndex:idx_trace_attempt,priority:1" json:"trace_id"`
	AttemptNum int         `gorm:"uniqueIndex:idx_trace_attempt,priority:2" json:"attempt_num"`

	ChannelID     uint   `gorm:"index" json:"channel_id"`
	ChannelName   string `gorm:"type:varchar(100)" json:"channel_name"`
	ModelConfigID uint   `json:"model_config_id"`
	Model         string `gorm:"type:varchar(100)" json:"model"`
	ChannelModel  string `gorm:"type:varchar(100)" json:"channel_model"`
	KeyID         uint   `json:"key_id"`
	KeyName       string `gorm:"type:varchar(200)" json:"key_name"`
	KeyMasked     string `gorm:"type:varchar(64)" json:"key_masked"`

	// UpstreamEndpointType 本次调用使用的上游协议
	UpstreamEndpointType string `gorm:"type:varchar(50)" json:"upstream_endpoint_type"`
	// Route 选路依据与候选状态
	Route *RouteTrace `gorm:"serializer:json;type:text" json:"route"`

	UpstreamURL        string `gorm:"type:varchar(1000)" json:"upstream_url"`
	DurationMS         int64  `json:"duration_ms"`
	UpstreamStatusCode int    `json:"upstream_status_code"`

	Success      bool   `json:"success"`
	FailureType  string `gorm:"type:varchar(30)" json:"failure_type"`
	FailureScope string `gorm:"type:varchar(30)" json:"failure_scope"`
	FailureStage string `gorm:"type:varchar(50)" json:"failure_stage"`
	ErrorMessage string `gorm:"type:varchar(500)" json:"error_message"`

	UpstreamRequestHeadersJSON string `gorm:"type:text" json:"upstream_request_headers_json"`
	UpstreamRequestBody        string `gorm:"type:text" json:"upstream_request_body"`
	UpstreamRequestBodySize    int64  `json:"upstream_request_body_size"`

	UpstreamResponseHeadersJSON string `gorm:"type:text" json:"upstream_response_headers_json"`
	UpstreamResponseBody        string `gorm:"type:text" json:"upstream_response_body"`
	UpstreamResponseBodySize    int64  `json:"upstream_response_body_size"`
}

// TableName 指定表名
func (RequestLogAttempt) TableName() string {
	return "request_log_attempts"
}
