package models

import (
	"time"

	"golang.org/x/crypto/bcrypt"
)

// DefaultAdminPassword 首次启动时创建的管理员初始密码
const DefaultAdminPassword = "123456"

// AdminUser 管理员用户模型
type AdminUser struct {
	ID           uint       `gorm:"primarykey" json:"id"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	Username     string     `gorm:"type:varchar(50);not null;uniqueIndex" json:"username"`
	PasswordHash string     `gorm:"type:varchar(100);not null" json:"-"`
	LastLoginAt  *time.Time `json:"last_login_at"`
	// PasswordChangedAt 之前签发的刷新令牌一律失效；精确到秒，与 JWT 签发时间一致
	PasswordChangedAt *time.Time `json:"-"`
}

// TableName 指定表名
func (AdminUser) TableName() string {
	return "admin_users"
}

// SetPassword 设置密码(自动哈希)
func (a *AdminUser) SetPassword(password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	a.PasswordHash = string(hash)
	return nil
}

// CheckPassword 验证密码
func (a *AdminUser) CheckPassword(password string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(password))
	return err == nil
}
