package proxy

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
)

// tokenUsageEvent 异步 token 统计事件
type tokenUsageEvent struct {
	modelConfigID    uint
	keyID            uint
	accessTokenID    uint
	promptTokens     int64
	completionTokens int64
	traceID          string
}

// TokenUsageRecorder 基于 worker pool 的 token 使用量异步写入器。
//
// 设计目标：
// - 控制 goroutine 数量，避免高 QPS 下无界增长
// - 合并同时写三张表的数据库抖动到固定 worker
// - 队列满时丢弃统计并告警，优先保障代理请求时延
type TokenUsageRecorder struct {
	logger          *slog.Logger
	modelConfigRepo *repository.ChannelModelConfigRepository
	channelKeyRepo  *repository.ChannelKeyRepository
	accessTokenRepo *repository.AccessTokenRepository

	ch            chan tokenUsageEvent
	wg            sync.WaitGroup
	mu            sync.RWMutex
	closed        bool
	stopOnce      sync.Once
	dropped       atomic.Uint64
	workerCtx     context.Context
	cancelWorkers context.CancelFunc
}

// NewTokenUsageRecorder 创建并启动 worker
func NewTokenUsageRecorder(
	logger *slog.Logger,
	modelConfigRepo *repository.ChannelModelConfigRepository,
	channelKeyRepo *repository.ChannelKeyRepository,
	accessTokenRepo *repository.AccessTokenRepository,
	queueSize, workers int,
) *TokenUsageRecorder {
	if queueSize <= 0 {
		queueSize = 1024
	}
	if workers <= 0 {
		workers = 4
	}
	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	r := &TokenUsageRecorder{
		logger:          logger,
		modelConfigRepo: modelConfigRepo,
		channelKeyRepo:  channelKeyRepo,
		accessTokenRepo: accessTokenRepo,
		ch:              make(chan tokenUsageEvent, queueSize),
		workerCtx:       workerCtx,
		cancelWorkers:   cancelWorkers,
	}
	for i := 0; i < workers; i++ {
		r.wg.Add(1)
		go r.worker()
	}
	return r
}

// Record 非阻塞投递事件。promptTokens 与 completionTokens 都为 0 时直接忽略。
// 队列满或关闭时丢弃统计，避免统计写入反压代理主链路。
func (r *TokenUsageRecorder) Record(event tokenUsageEvent) {
	if event.promptTokens == 0 && event.completionTokens == 0 {
		return
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return
	}
	select {
	case r.ch <- event:
	default:
		dropped := r.dropped.Add(1)
		if r.logger != nil && (dropped == 1 || dropped%100 == 0) {
			r.logger.Warn("Token 统计队列已满，已丢弃统计事件",
				slog.Uint64("dropped_total", dropped),
				slog.Int("queue_capacity", cap(r.ch)),
			)
		}
	}
}

func (r *TokenUsageRecorder) worker() {
	defer r.wg.Done()
	for {
		// Close 时优先退出，避免停机时在满队列上串行等待大量数据库超时。
		if r.workerCtx.Err() != nil {
			return
		}
		select {
		case <-r.workerCtx.Done():
			return
		case ev, ok := <-r.ch:
			if !ok {
				return
			}
			r.process(ev)
		}
	}
}

func (r *TokenUsageRecorder) process(ev tokenUsageEvent) {
	ctx, cancel := context.WithTimeout(r.workerCtx, 5*time.Second)
	defer cancel()

	if ev.modelConfigID != 0 {
		if err := r.modelConfigRepo.IncrementTokenUsage(ctx, ev.modelConfigID, ev.promptTokens, ev.completionTokens); err != nil {
			r.logger.Warn("更新模型配置 token 统计失败",
				slog.String("trace_id", ev.traceID),
				slog.String("error", err.Error()),
			)
		}
	}
	if ev.keyID != 0 {
		if err := r.channelKeyRepo.IncrementTokenUsage(ctx, ev.keyID, ev.promptTokens, ev.completionTokens); err != nil {
			r.logger.Warn("更新密钥 token 统计失败",
				slog.String("trace_id", ev.traceID),
				slog.String("error", err.Error()),
			)
		}
	}
	if ev.accessTokenID != 0 {
		if err := r.accessTokenRepo.IncrementTokenUsage(ctx, ev.accessTokenID, ev.promptTokens, ev.completionTokens); err != nil {
			r.logger.Warn("更新访问令牌 token 统计失败",
				slog.String("trace_id", ev.traceID),
				slog.String("error", err.Error()),
			)
		}
	}
}

// RecordUsage 用量事实采用有界同步提交；不会在队列满时静默丢弃。
func (r *TokenUsageRecorder) RecordUsage(record *models.RequestUsageRecord) {
	if r == nil || r.modelConfigRepo == nil {
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		r.dropped.Add(1)
		return
	}
	r.wg.Add(1)
	r.mu.Unlock()
	defer r.wg.Done()
	ctx, cancel := context.WithTimeout(r.workerCtx, 5*time.Second)
	defer cancel()
	var err error
	for retry := 0; retry < 3; retry++ {
		err = r.modelConfigRepo.SaveUsage(ctx, record)
		if err == nil {
			return
		}
		if ctx.Err() != nil {
			break
		}
		select {
		case <-time.After(time.Duration(retry+1) * 100 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	r.dropped.Add(1)
	r.logger.Error("用量事实写入失败", slog.String("trace_id", record.TraceID), slog.Int("attempt_num", record.AttemptNum), slog.String("error", err.Error()))
}

func (r *TokenUsageRecorder) Close() {
	r.stopOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		close(r.ch)
		r.mu.Unlock()
		done := make(chan struct{})
		go func() { r.wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			if r.cancelWorkers != nil {
				r.cancelWorkers()
			}
			<-done
		}
		if r.cancelWorkers != nil {
			r.cancelWorkers()
		}
	})
}
