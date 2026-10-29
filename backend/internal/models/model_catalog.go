package models

import "time"

// ModelCatalogEntry 公开模型库条目（来自 models.dev 等外部数据源的本地缓存）
type ModelCatalogEntry struct {
	// ID 规范模型标识，形如 "anthropic/claude-opus-4-5"
	ID         string `json:"id" gorm:"type:varchar(200);primaryKey"`
	Vendor     string `json:"vendor" gorm:"type:varchar(64);not null;index"`
	VendorName string `json:"vendor_name" gorm:"type:varchar(100);not null"`
	// ModelID 厂商侧模型名，形如 "claude-opus-4-5"
	ModelID     string `json:"model_id" gorm:"type:varchar(200);not null;index"`
	Description string `json:"description" gorm:"type:text"`
	Status      string `json:"status" gorm:"type:varchar(20);not null;default:''"` // ""、beta、alpha、deprecated
	LastUpdated string `json:"last_updated" gorm:"type:varchar(20)"`

	ModelSpec `gorm:"embedded"`

	SyncedAt time.Time `json:"synced_at" gorm:"index"`
}

// TableName 指定表名
func (ModelCatalogEntry) TableName() string {
	return "model_catalog"
}
