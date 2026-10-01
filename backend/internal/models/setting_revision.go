package models

import "time"

// SettingRevision 保留配置批次的前后值，供应用失败后恢复；只经管理员接口访问。
type SettingRevision struct {
	ID         uint      `gorm:"primarykey" json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	BeforeJSON string    `gorm:"type:text" json:"-"`
	AfterJSON  string    `gorm:"type:text" json:"-"`
}
