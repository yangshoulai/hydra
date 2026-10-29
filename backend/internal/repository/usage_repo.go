package repository

import (
	"context"
	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SaveUsage 与派生累计值一起提交，唯一尝试键防止重试写入重复计数。
func (r *ChannelModelConfigRepository) SaveUsage(ctx context.Context, record *models.RequestUsageRecord) error {
	// 回滚后的自增 ID 可能被其他事务使用，重试始终以尝试唯一键插入。
	copy := *record
	copy.ID = 0
	record = &copy
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "trace_id"}, {Name: "attempt_num"}}, DoNothing: true}).Create(record)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		if record.CostUSD != nil && *record.CostUSD > 0 && record.AccessTokenID != 0 {
			if err := tx.Model(&models.AccessToken{}).Where("id = ?", record.AccessTokenID).
				Update("cost_usd", gorm.Expr("cost_usd + ?", *record.CostUSD)).Error; err != nil {
				return err
			}
		}
		input, output := record.Usage.LegacyCounts()
		if input == 0 && output == 0 {
			return nil
		}
		for _, target := range []struct {
			model any
			id    uint
		}{{&models.ChannelModelConfig{}, record.ModelConfigID}, {&models.ChannelKey{}, record.KeyID}, {&models.AccessToken{}, record.AccessTokenID}} {
			if target.id == 0 {
				continue
			}
			if err := tx.Model(target.model).Where("id = ?", target.id).Updates(map[string]any{
				"prompt_tokens": gorm.Expr("prompt_tokens + ?", input), "completion_tokens": gorm.Expr("completion_tokens + ?", output),
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
