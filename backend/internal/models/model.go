package models

import (
	"database/sql/driver"
	"encoding/json"
	"strings"
	"time"
)

// 模型来源
const (
	ModelSourceManual  = "manual"
	ModelSourceCatalog = "catalog"
)

// StringList 以 JSON 文本存储的字符串列表
type StringList []string

// Scan 实现 sql.Scanner 接口
func (l *StringList) Scan(value any) error {
	var raw []byte
	switch v := value.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		*l = StringList{}
		return nil
	}
	if strings.TrimSpace(string(raw)) == "" {
		*l = StringList{}
		return nil
	}
	var items []string
	if err := json.Unmarshal(raw, &items); err != nil {
		*l = StringList{}
		return nil
	}
	*l = items
	return nil
}

// Value 实现 driver.Valuer 接口
func (l StringList) Value() (driver.Value, error) {
	if l == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]string(l))
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// ModelSpec 模型元数据：能力、模态、上下文限制与价格。
//
// 统一模型与模型库条目共用该结构，模型库同步时整体覆盖。
// 价格单位为美元 / 百万 Token，nil 表示未知。
type ModelSpec struct {
	DisplayName      string     `json:"display_name" gorm:"type:varchar(200);comment:展示名称"`
	Family           string     `json:"family" gorm:"type:varchar(100);comment:模型系列"`
	Reasoning        bool       `json:"reasoning" gorm:"not null;default:false;comment:支持推理"`
	ToolCall         bool       `json:"tool_call" gorm:"not null;default:false;comment:支持工具调用"`
	StructuredOutput bool       `json:"structured_output" gorm:"not null;default:false;comment:支持结构化输出"`
	Attachment       bool       `json:"attachment" gorm:"not null;default:false;comment:支持附件输入"`
	OpenWeights      bool       `json:"open_weights" gorm:"not null;default:false;comment:开放权重"`
	InputModalities  StringList `json:"input_modalities" gorm:"type:text;comment:输入模态"`
	OutputModalities StringList `json:"output_modalities" gorm:"type:text;comment:输出模态"`
	ContextWindow    int64      `json:"context_window" gorm:"not null;default:0;comment:上下文窗口"`
	MaxOutput        int64      `json:"max_output" gorm:"not null;default:0;comment:最大输出"`
	InputPrice       *float64   `json:"input_price" gorm:"comment:输入价格(USD/1M)"`
	OutputPrice      *float64   `json:"output_price" gorm:"comment:输出价格(USD/1M)"`
	CacheReadPrice   *float64   `json:"cache_read_price" gorm:"comment:缓存读取价格(USD/1M)"`
	CacheWritePrice  *float64   `json:"cache_write_price" gorm:"comment:缓存写入价格(USD/1M)"`
	Knowledge        string     `json:"knowledge" gorm:"type:varchar(20);comment:知识截止"`
	ReleaseDate      string     `json:"release_date" gorm:"type:varchar(20);comment:发布日期"`
}

// Model 统一模型定义
type Model struct {
	ID     uint   `json:"id" gorm:"primarykey"`
	Name   string `json:"name" gorm:"type:varchar(100);not null;uniqueIndex;comment:统一模型名称"`
	Vendor string `json:"vendor" gorm:"type:varchar(64);not null;default:'';index;comment:厂商标识"`
	Remark string `json:"remark" gorm:"type:varchar(500);comment:备注"`

	ModelSpec `gorm:"embedded"`

	Source    string     `json:"source" gorm:"type:varchar(20);not null;default:'manual';comment:来源"`
	CatalogID *string    `json:"catalog_id" gorm:"type:varchar(200);index;comment:关联模型库条目"`
	AutoSync  bool       `json:"auto_sync" gorm:"not null;default:false;comment:随模型库自动更新"`
	SyncedAt  *time.Time `json:"synced_at"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// TableName 指定表名
func (Model) TableName() string {
	return "models"
}
