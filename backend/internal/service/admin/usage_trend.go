package admin

import (
	"context"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"github.com/yangshoulai/hydra/internal/service/config"
	"sort"
	"sync"
	"time"
	_ "time/tzdata"
)

type ModelUsageTrend struct {
	Dates         []string                   `json:"dates"`
	Rows          []repository.ModelUsageDay `json:"rows"`
	Timezone      string                     `json:"timezone"`
	RetentionDays int                        `json:"retention_days"`
	CoverageStart *time.Time                 `json:"coverage_start"`
	GeneratedAt   time.Time                  `json:"generated_at"`
}

type usageTrendCache struct {
	mu      sync.Mutex
	key     string
	value   *ModelUsageTrend
	expires time.Time
}

func (s *DashboardService) SetSettings(settings *config.SettingService) { s.settings = settings }
func (s *DashboardService) GetUsageTrend(ctx context.Context, days int, timezone string) (*ModelUsageTrend, error) {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, err
	}
	retention := 7
	if s.settings != nil {
		retention = s.settings.GetInt(ctx, models.SettingLogRetentionDays, 7)
	}
	if days <= 0 {
		days = 7
	}
	if days > retention {
		days = retention
	}
	if days > 30 {
		days = 30
	}
	if days < 1 {
		days = 1
	}
	now := time.Now().In(location)
	key := timezone + ":" + now.Format("2006-01-02") + ":" + time.Duration(days).String()
	s.usageCache.mu.Lock()
	defer s.usageCache.mu.Unlock()
	if s.usageCache.value != nil && s.usageCache.key == key && time.Now().Before(s.usageCache.expires) {
		return s.usageCache.value, nil
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	starts := make([]time.Time, days+1)
	dates := make([]string, days)
	for i := range starts {
		starts[i] = today.AddDate(0, 0, i-days+1)
		if i < days {
			dates[i] = starts[i].Format("2006-01-02")
		}
	}
	rows, coverage, err := s.requestLogRepo.AggregateUsageDays(ctx, starts)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []repository.ModelUsageDay{}
	}
	for i := range rows {
		for day := range dates {
			if rows[i].Date == dates[day] {
				rows[i].StartAtMS = starts[day].UnixMilli()
				rows[i].EndAtMS = starts[day+1].UnixMilli() - 1
				break
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Date == rows[j].Date {
			return rows[i].Model < rows[j].Model
		}
		return rows[i].Date < rows[j].Date
	})
	result := &ModelUsageTrend{Dates: dates, Rows: rows, Timezone: timezone, RetentionDays: retention, CoverageStart: coverage, GeneratedAt: now}
	s.usageCache.key = key
	s.usageCache.value = result
	s.usageCache.expires = time.Now().Add(30 * time.Second)
	return result, nil
}
