// Package pricing 按统一模型价格估算请求费用。
//
// 价格来自模型管理（多为 models.dev 的官方定价），单位为美元 / 百万 Token；
// 费用是按官方定价的估算，不代表渠道的实际结算价。
package pricing

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/repository"
)

const defaultCacheTTL = 30 * time.Second

// Price 单个模型的价格（美元 / 百万 Token），nil 表示未知
type Price struct {
	Input      *float64
	Output     *float64
	CacheRead  *float64
	CacheWrite *float64
}

// Cost 按用量估算费用（美元）。
//
// 用量口径：InputTokens 含缓存读写，OutputTokens 含推理。缓存读写缺少单独价格时按输入价计；
// 输入或输出用量缺失（partial）、用量无效、或需要的价格未知时返回 nil，
// 避免把未知记成 0 或低估费用。
func Cost(price Price, usage *endpoint.TokenUsage) *float64 {
	if usage == nil || usage.Status == "invalid" || usage.Status == "missing" {
		return nil
	}
	if usage.InputTokens == nil || usage.OutputTokens == nil {
		return nil
	}
	total := 0.0
	if usage.InputTokens != nil && *usage.InputTokens > 0 {
		if price.Input == nil {
			return nil
		}
		cacheRead := valueOf(usage.CacheReadInputTokens)
		cacheWrite := valueOf(usage.CacheWriteInputTokens)
		uncached := *usage.InputTokens - cacheRead - cacheWrite
		if uncached < 0 {
			uncached = 0
		}
		total += float64(uncached) * *price.Input
		total += float64(cacheRead) * priceOr(price.CacheRead, *price.Input)
		total += float64(cacheWrite) * priceOr(price.CacheWrite, *price.Input)
	}
	if usage.OutputTokens != nil && *usage.OutputTokens > 0 {
		if price.Output == nil {
			return nil
		}
		total += float64(*usage.OutputTokens) * *price.Output
	}
	cost := total / 1_000_000
	return &cost
}

func valueOf(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func priceOr(p *float64, fallback float64) float64 {
	if p == nil {
		return fallback
	}
	return *p
}

// Book 带短期缓存的模型价格表。代理热路径读取缓存，过期后单次查询刷新。
type Book struct {
	modelRepo *repository.ModelRepository
	logger    *slog.Logger
	ttl       time.Duration

	mu       sync.Mutex
	prices   map[string]Price
	loadedAt time.Time
}

// NewBook 创建价格表
func NewBook(modelRepo *repository.ModelRepository, logger *slog.Logger) *Book {
	return &Book{modelRepo: modelRepo, logger: logger, ttl: defaultCacheTTL}
}

// Invalidate 使缓存失效（模型价格变更后调用）
func (b *Book) Invalidate() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.loadedAt = time.Time{}
	b.mu.Unlock()
}

// Lookup 查询统一模型价格；未配置价格时 ok 为 false
func (b *Book) Lookup(ctx context.Context, model string) (Price, bool) {
	if b == nil || model == "" {
		return Price{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.prices == nil || time.Since(b.loadedAt) > b.ttl {
		b.reload(ctx)
	}
	price, ok := b.prices[model]
	return price, ok
}

// Cost 估算某模型一次调用的费用，价格或用量未知时返回 nil
func (b *Book) Cost(ctx context.Context, model string, usage *endpoint.TokenUsage) *float64 {
	price, ok := b.Lookup(ctx, model)
	if !ok {
		return nil
	}
	return Cost(price, usage)
}

func (b *Book) reload(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	rows, err := b.modelRepo.ListPrices(ctx)
	if err != nil {
		// 刷新失败时沿用旧价格，稍后重试
		if b.logger != nil {
			b.logger.Warn("加载模型价格失败", slog.String("error", err.Error()))
		}
		if b.prices == nil {
			b.prices = map[string]Price{}
		}
		b.loadedAt = time.Now().Add(-b.ttl + 5*time.Second)
		return
	}
	prices := make(map[string]Price, len(rows))
	for _, row := range rows {
		prices[row.Name] = Price{Input: row.InputPrice, Output: row.OutputPrice, CacheRead: row.CacheReadPrice, CacheWrite: row.CacheWritePrice}
	}
	b.prices = prices
	b.loadedAt = time.Now()
}
