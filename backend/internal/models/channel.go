package models

import (
	"time"
)

// Channel 渠道模型
type Channel struct {
	ID          uint      `gorm:"primarykey" json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Name        string    `gorm:"type:varchar(100);not null;uniqueIndex" json:"name"`
	BaseURL     string    `gorm:"type:varchar(500);not null" json:"base_url"`
	UseProxy    bool      `gorm:"not null;default:false" json:"use_proxy"`
	Weight      int       `gorm:"not null;default:100;index" json:"weight"`                 // 仅作为渠道模型配置的初始权重来源
	Status      string    `gorm:"type:varchar(20);not null;default:'active'" json:"status"` // active, inactive
	Description string    `gorm:"type:text" json:"description"`

	// nil 不启用档案，空字符串与模型测试默认选项一致，仅使用测试 UA。
	ProxyHeaderProfileID *string `gorm:"type:text" json:"proxy_header_profile_id"`
	// 兼容 2.5.1 手填配置，显式切换到档案或关闭补充时清空。
	ProxyDefaultHeaders map[string]string `gorm:"serializer:json;type:text" json:"proxy_default_headers,omitempty"`
	// BodyRules 请求体改写规则（强制/默认/删除参数、数值上下限）
	BodyRules []BodyRule `gorm:"serializer:json;type:text" json:"body_rules,omitempty"`

	// 余额查询：BalanceProvider 为空表示不查询
	BalanceProvider    string   `gorm:"type:varchar(30);not null;default:''" json:"balance_provider"`
	BalanceThreshold   *float64 `json:"balance_threshold"`                                  // 低于该值时通知
	BalanceAutoDisable bool     `gorm:"not null;default:false" json:"balance_auto_disable"` // 余额耗尽时自动停用密钥

	// 关联
	ChannelKeys  []ChannelKey         `gorm:"foreignKey:ChannelID;constraint:OnDelete:CASCADE" json:"channel_keys,omitempty"`
	ModelConfigs []ChannelModelConfig `gorm:"foreignKey:ChannelID;constraint:OnDelete:CASCADE" json:"model_configs,omitempty"`
}

// TableName 指定表名
func (Channel) TableName() string {
	return "channels"
}

// IsActive 检查渠道是否激活
func (c *Channel) IsActive() bool {
	return c.Status == "active"
}

// 余额查询提供方
const (
	BalanceProviderOpenAICompatible = "openai_compatible" // one-api / new-api 计费接口
	BalanceProviderOpenRouter       = "openrouter"
	BalanceProviderDeepSeek         = "deepseek"
	BalanceProviderSiliconFlow      = "siliconflow"
	BalanceProviderMoonshot         = "moonshot"
)

// SupportedBalanceProviders 支持的余额查询提供方
var SupportedBalanceProviders = []string{
	BalanceProviderOpenAICompatible, BalanceProviderOpenRouter, BalanceProviderDeepSeek,
	BalanceProviderSiliconFlow, BalanceProviderMoonshot,
}
