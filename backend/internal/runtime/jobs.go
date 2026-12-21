package runtime

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	notificationService "github.com/yangshoulai/hydra/internal/service/notification"
	proxyService "github.com/yangshoulai/hydra/internal/service/proxy"
	quotaService "github.com/yangshoulai/hydra/internal/service/quota"
	schedulerService "github.com/yangshoulai/hydra/internal/service/scheduler"
	"gorm.io/gorm"
)

// registerNotificationJobs 注册与系统通知相关的后台检查任务。
func registerNotificationJobs(
	cron *schedulerService.CronScheduler,
	logger *slog.Logger,
	db *gorm.DB,
	proxySvc *proxyService.ProxyService,
	notifier *notificationService.Service,
	requestLogRepo *repository.RequestLogRepository,
) {
	var lastDropped uint64
	if err := cron.AddJob("recorder-drop-check", "0 * * * * *", func(context.Context) error {
		var total uint64
		for _, stat := range proxySvc.RecorderQueues() {
			total += stat.Dropped
		}
		if total <= lastDropped {
			return nil
		}
		delta := total - lastDropped
		lastDropped = total
		notifier.NotifyAsync(notificationService.Event{
			Type: models.NotificationEventRecorderDropped, Title: "日志/用量写入队列发生丢弃", CreatedAt: time.Now(),
			DedupKey: "recorder", DedupWindow: 30 * time.Minute,
			Fields: []notificationService.Field{
				{Name: "最近一分钟丢弃", Value: fmt.Sprintf("%d", delta)},
				{Name: "累计丢弃", Value: fmt.Sprintf("%d", total)},
				{Name: "建议", Value: "数据库写入过慢或流量突增，请检查磁盘与 SQLite WAL 大小"},
			},
		})
		return nil
	}); err != nil {
		logger.Warn("添加写入队列检查任务失败", slog.String("error", err.Error()))
	}

	// 每天 09:03 推送过去 24 小时用量摘要
	if err := cron.AddJob("daily-usage-summary", "0 3 9 * * *", func(ctx context.Context) error {
		if !notifier.Enabled(ctx, models.NotificationEventDailySummary) {
			return nil
		}
		since := time.Now().Add(-24 * time.Hour)
		summary, err := requestLogRepo.AggregateSummary(ctx, since)
		if err != nil {
			return err
		}
		var cost struct{ Total *float64 }
		_ = db.WithContext(ctx).Model(&models.RequestLog{}).Select("SUM(cost_usd) AS total").Where("created_at >= ?", since).Scan(&cost).Error
		successRate := "0%"
		if summary.TotalRequests > 0 {
			successRate = fmt.Sprintf("%.2f%%", float64(summary.SuccessRequests)*100/float64(summary.TotalRequests))
		}
		fields := []notificationService.Field{
			{Name: "请求总数", Value: fmt.Sprintf("%d", summary.TotalRequests)},
			{Name: "成功率", Value: successRate},
			{Name: "失败请求", Value: fmt.Sprintf("%d", summary.FailedRequests)},
			{Name: "输入 Token", Value: fmt.Sprintf("%d", summary.TotalPromptTokens)},
			{Name: "输出 Token", Value: fmt.Sprintf("%d", summary.TotalCompletionTokens)},
		}
		if cost.Total != nil {
			fields = append(fields, notificationService.Field{Name: "估算费用", Value: fmt.Sprintf("$%.4f", *cost.Total)})
		}
		return notifier.Notify(ctx, notificationService.Event{
			Type: models.NotificationEventDailySummary, Title: "过去 24 小时用量摘要", CreatedAt: time.Now(), Fields: fields,
		})
	}); err != nil {
		logger.Warn("添加每日用量摘要任务失败", slog.String("error", err.Error()))
	}
}

func notifyCatalogSyncFailure(notifier *notificationService.Service, err error) {
	if err == nil || notifier == nil {
		return
	}
	notifier.NotifyAsync(notificationService.Event{
		Type: models.NotificationEventCatalogSyncFailed, Title: "模型库同步失败", CreatedAt: time.Now(),
		DedupKey: "catalog", DedupWindow: 6 * time.Hour,
		Fields: []notificationService.Field{{Name: "错误", Value: err.Error()}},
	})
}

// newBudgetAlert 令牌预算达到 80% / 100% 时发送通知（每个周期每个级别一次）。
func newBudgetAlert(notifier *notificationService.Service) quotaService.AlertFunc {
	return func(tokenID uint, tokenName string, level int, spent, budget float64, period string) {
		title := "令牌预算已用 80%"
		if level >= 100 {
			title = "令牌预算已用尽，后续请求将被拒绝"
		}
		notifier.NotifyAsync(notificationService.Event{
			Type: models.NotificationEventTokenBudget, Title: title, CreatedAt: time.Now(),
			DedupKey: fmt.Sprintf("%d|%d|%s", tokenID, level, period), DedupWindow: time.Hour,
			Fields: []notificationService.Field{
				{Name: "令牌", Value: fmt.Sprintf("%s (#%d)", tokenName, tokenID)},
				{Name: "周期", Value: period},
				{Name: "已用", Value: fmt.Sprintf("$%.4f", spent)},
				{Name: "预算", Value: fmt.Sprintf("$%.4f", budget)},
			},
		})
	}
}
