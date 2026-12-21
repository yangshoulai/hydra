package models

import "time"

// 熔断事件类型
const (
	CircuitEventCooling     = "cooling"      // 连续软故障进入冷却
	CircuitEventInactive    = "inactive"     // 硬故障停用
	CircuitEventRecovered   = "recovered"    // 调用成功退出熔断
	CircuitEventRateLimited = "rate_limited" // 上游 Retry-After 限流暂停
	CircuitEventManualClear = "manual_clear" // 管理员手动清除
)

// CircuitEvent 熔断状态变更事件，仅在状态切换时写入，用于事后回溯。
type CircuitEvent struct {
	ID           uint       `gorm:"primarykey" json:"id"`
	CreatedAt    time.Time  `gorm:"index" json:"created_at"`
	Kind         string     `gorm:"type:varchar(10);not null;index:idx_circuit_events_target,priority:1" json:"kind"` // key / model
	TargetID     uint       `gorm:"not null;index:idx_circuit_events_target,priority:2" json:"target_id"`
	ChannelID    uint       `gorm:"index" json:"channel_id"`
	ChannelName  string     `gorm:"type:varchar(100)" json:"channel_name"`
	Model        string     `gorm:"type:varchar(100)" json:"model"`
	ChannelModel string     `gorm:"type:varchar(100)" json:"channel_model"`
	Event        string     `gorm:"type:varchar(20);not null;index" json:"event"`
	FailureCount int        `json:"failure_count"`
	Reason       string     `gorm:"type:varchar(500)" json:"reason"`
	TraceID      string     `gorm:"type:varchar(64)" json:"trace_id"`
	Until        *time.Time `json:"until"`
}

// TableName 指定表名
func (CircuitEvent) TableName() string {
	return "circuit_events"
}
