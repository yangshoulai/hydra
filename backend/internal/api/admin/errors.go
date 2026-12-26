package admin

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

// isDuplicateError 判断写入是否违反唯一约束（SQLite 驱动未启用错误翻译时按消息识别）
func isDuplicateError(err error) bool {
	return err != nil && (errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(err.Error(), "UNIQUE constraint failed"))
}
