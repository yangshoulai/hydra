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

// RequestLogEvent 请求日志异步写入事件
type RequestLogEvent struct {
	Log      *models.RequestLog
	Detail   *models.RequestLogDetail
	Attempts []*models.RequestLogAttempt
	Update   bool
}

// RequestLogRecorder 基于 worker pool 的请求日志异步写入器
//
// 队列满时主动降级丢弃日志，不能反向阻塞代理请求；workers 按事务写入。
// 调用方负责组装已脱敏的头信息；本组件不读取设置。
type RequestLogRecorder struct {
	logger *slog.Logger
	repo   *repository.RequestLogRepository

	ch            chan RequestLogEvent
	wg            sync.WaitGroup
	mu            sync.RWMutex
	closed        bool
	stopOnce      sync.Once
	dropped       atomic.Uint64
	workerCtx     context.Context
	cancelWorkers context.CancelFunc
}

// NewRequestLogRecorder 创建并启动 workers
func NewRequestLogRecorder(
	logger *slog.Logger,
	repo *repository.RequestLogRepository,
	queueSize, workers int,
) *RequestLogRecorder {
	if queueSize <= 0 {
		queueSize = 1024
	}
	if workers <= 0 {
		workers = 2
	}
	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	r := &RequestLogRecorder{
		logger:        logger,
		repo:          repo,
		ch:            make(chan RequestLogEvent, queueSize),
		workerCtx:     workerCtx,
		cancelWorkers: cancelWorkers,
	}
	for i := 0; i < workers; i++ {
		r.wg.Add(1)
		go r.worker()
	}
	return r
}

// Record 非阻塞投递事件。队列满或关闭时丢弃日志，保证日志系统不会拖慢代理。
func (r *RequestLogRecorder) Record(event RequestLogEvent) {
	if event.Log == nil {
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
		if event.Update {
			// 已创建 Pending 的请求不能丢失完成事件，否则会永久停留在处理中。
			r.process(event)
			return
		}
		dropped := r.dropped.Add(1)
		if r.logger != nil && (dropped == 1 || dropped%100 == 0) {
			r.logger.Warn("请求日志队列已满，已丢弃日志事件",
				slog.Uint64("dropped_total", dropped),
				slog.Int("queue_capacity", cap(r.ch)),
			)
		}
	}
}

// StartPending 必须先于异步完成事件执行，避免更新事件抢先入库。
func (r *RequestLogRecorder) StartPending(log *models.RequestLog, detail *models.RequestLogDetail) bool {
	if r == nil || log == nil {
		return false
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return false
	}
	r.wg.Add(1)
	r.mu.Unlock()
	defer r.wg.Done()
	ctx, cancel := context.WithTimeout(r.workerCtx, 5*time.Second)
	defer cancel()
	if err := r.repo.CreatePending(ctx, log, detail); err != nil {
		r.dropped.Add(1)
		r.logger.Warn("创建待处理请求日志失败", slog.String("trace_id", log.TraceID), slog.String("error", err.Error()))
		return false
	}
	return true
}

func (r *RequestLogRecorder) UpdatePendingMetadata(log *models.RequestLog) {
	if r == nil || log == nil {
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.wg.Add(1)
	r.mu.Unlock()
	defer r.wg.Done()
	ctx, cancel := context.WithTimeout(r.workerCtx, 2*time.Second)
	defer cancel()
	if err := r.repo.UpdatePendingMetadata(ctx, log); err != nil {
		r.dropped.Add(1)
		r.logger.Warn("更新待处理请求元信息失败", slog.String("trace_id", log.TraceID), slog.String("error", err.Error()))
	}
}

func (r *RequestLogRecorder) worker() {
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

func (r *RequestLogRecorder) process(ev RequestLogEvent) {
	ctx, cancel := context.WithTimeout(r.workerCtx, 10*time.Second)
	defer cancel()

	var err error
	for retry := 0; retry < 3; retry++ {
		if ev.Update {
			err = r.repo.CompleteWithTx(ctx, ev.Log, ev.Detail, ev.Attempts)
		} else {
			err = r.repo.CreateWithTx(ctx, ev.Log, ev.Detail, ev.Attempts)
		}
		if err == nil || ctx.Err() != nil {
			break
		}
		select {
		case <-time.After(time.Duration(retry+1) * 100 * time.Millisecond):
		case <-ctx.Done():
		}
	}

	if err != nil {
		r.dropped.Add(1)
		r.logger.Warn("写入请求日志失败",
			slog.String("trace_id", ev.Log.TraceID),
			slog.String("error", err.Error()),
		)
	}
}

// Close 停止接收并限时排空完成事件；超时后取消数据库操作。
func (r *RequestLogRecorder) Close() {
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
			if r.logger != nil {
				r.logger.Warn("请求日志排空超时", slog.Int("pending", len(r.ch)))
			}
			<-done
		}
		if r.cancelWorkers != nil {
			r.cancelWorkers()
		}
	})
}
