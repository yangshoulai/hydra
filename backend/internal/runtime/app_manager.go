package runtime

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultRestartMergeWindow = 300 * time.Millisecond
	defaultStopTimeout        = 10 * time.Second
)

// AppManager 负责管理 App 生命周期（启动、重启、优雅停止）
//
// 关键点：
// 1. 当需要重启的系统设置变更时，通过 OnConfigChanged 触发重启。
// 2. 对重启请求做合并，避免短时间内重复重启。
// 3. 重启流程：先优雅停止旧实例，再启动新实例（允许短暂中断）。
type AppManager struct {
	logger  *slog.Logger
	dataDir string

	mu          sync.RWMutex
	lifecycleMu sync.Mutex
	current     *App
	nextID      int64
	applyState  string
	applyError  string

	restartCh    chan string
	shutdownCh   chan struct{}
	loopRunning  atomic.Bool
	restarting   atomic.Bool
	shutdownOnce sync.Once
}

var restartRequiredCategories = map[string]struct{}{
	"server":   {},
	"security": {},
	"unknown":  {},
}

// NewAppManager 创建 AppManager。
func NewAppManager(logger *slog.Logger, dataDir string) *AppManager {
	return &AppManager{
		logger:     logger,
		dataDir:    dataDir,
		restartCh:  make(chan string, 1),
		shutdownCh: make(chan struct{}),
	}
}

// Start 启动首个 App，并启动重启调度循环
func (m *AppManager) Start() error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	select {
	case <-m.shutdownCh:
		return fmt.Errorf("应用管理器已停止")
	default:
	}
	if !m.loopRunning.CompareAndSwap(false, true) {
		return nil
	}

	if err := m.startNewApp("initial_start"); err != nil {
		m.loopRunning.Store(false)
		return err
	}

	go m.loop()
	return nil
}

func (m *AppManager) loop() {
	for {
		select {
		case reason := <-m.restartCh:
			reason = normalizeReason(reason)

			// 短暂合并窗口，避免一次批量设置触发多次重启
			mergeDeadline := time.NewTimer(defaultRestartMergeWindow)
			for {
				select {
				case <-m.shutdownCh:
					mergeDeadline.Stop()
					m.loopRunning.Store(false)
					return
				case moreReason := <-m.restartCh:
					reason = normalizeReason(moreReason)
				case <-mergeDeadline.C:
					goto restart
				}
			}
		restart:
			if !mergeDeadline.Stop() {
				select {
				case <-mergeDeadline.C:
				default:
				}
			}
			if err := m.restart(reason); err != nil {
				m.logger.Error("应用重启失败", slog.String("reason", reason), slog.String("error", err.Error()))
			}
		case <-m.shutdownCh:
			m.loopRunning.Store(false)
			return
		}
	}
}

func (m *AppManager) restart(reason string) error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	select {
	case <-m.shutdownCh:
		return nil
	default:
	}
	if !m.restarting.CompareAndSwap(false, true) {
		m.logger.Warn("已有重启流程在执行，忽略重复请求", slog.String("reason", reason))
		return nil
	}
	defer m.restarting.Store(false)

	m.logger.Info("开始重启应用", slog.String("reason", reason))

	m.mu.RLock()
	oldApp := m.current
	m.mu.RUnlock()

	var reserved net.Listener
	if oldApp != nil {
		port, _, _, _ := oldApp.Components.Services.SettingService.GetServerConfig(context.Background())
		addr := fmt.Sprintf(":%d", port)
		if addr != oldApp.Server.Addr {
			var err error
			reserved, err = net.Listen("tcp", addr)
			if err != nil {
				m.setApplyState("failed", "新端口监听失败，原服务继续运行："+err.Error())
				return err
			}
		}
	}
	if oldApp != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), defaultStopTimeout)
		err := oldApp.Stop(stopCtx)
		cancel()
		if err != nil {
			m.logger.Warn("旧实例停止存在异常", slog.String("error", err.Error()))
		}
	}
	if err := m.startNewAppWithListener(reason, reserved); err != nil {
		if reserved != nil {
			_ = reserved.Close()
		}
		// 重建资源后恢复最近可用的监听配置，保留管理入口以修正配置。
		if oldApp != nil {
			fallback, recoveryErr := NewApp(atomic.AddInt64(&m.nextID, 1), m.dataDir, m.logger, m)
			if recoveryErr == nil {
				fallback.Server.Addr = oldApp.Server.Addr
				fallback.Server.ReadTimeout = oldApp.Server.ReadTimeout
				fallback.Server.WriteTimeout = oldApp.Server.WriteTimeout
				fallback.Server.MaxHeaderBytes = oldApp.Server.MaxHeaderBytes
				recoveryErr = fallback.Start()
				if recoveryErr == nil {
					m.mu.Lock()
					m.current = fallback
					m.mu.Unlock()
				} else {
					_ = fallback.Stop(context.Background())
				}
			}
			if recoveryErr != nil {
				m.setApplyState("failed", err.Error()+"；恢复失败："+recoveryErr.Error())
				return err
			}
		}
		m.setApplyState("failed", err.Error()+"；已恢复原监听配置")
		return err
	}
	m.setApplyState("applied", "")

	m.logger.Info("应用重启完成", slog.String("reason", reason))
	return nil
}

func (m *AppManager) startNewApp(reason string) error { return m.startNewAppWithListener(reason, nil) }

func (m *AppManager) startNewAppWithListener(reason string, listener net.Listener) error {
	id := atomic.AddInt64(&m.nextID, 1)
	newApp, err := NewApp(id, m.dataDir, m.logger, m)
	if err != nil {
		return fmt.Errorf("创建新 App 失败: %w", err)
	}
	if err := newApp.startWithListener(listener); err != nil {
		_ = newApp.Stop(context.Background())
		return fmt.Errorf("启动新 App 失败: %w", err)
	}

	m.mu.Lock()
	m.current = newApp
	m.mu.Unlock()

	m.logger.Info("新 App 实例已启动", slog.Int64("app_id", id), slog.String("reason", reason))
	return nil
}

// RequestRestart 请求重启
func (m *AppManager) RequestRestart(reason string) {
	select {
	case <-m.shutdownCh:
		return
	default:
	}
	m.setApplyState("pending_restart", "")
	select {
	case m.restartCh <- normalizeReason(reason):
	default:
		// 通道满表示已有重启请求在排队，忽略即可
	}
}

// OnConfigChanged 实现 ConfigListener，配置变更时重启 App
func (m *AppManager) OnConfigChanged(_ context.Context, category string) {
	if _, requiresRestart := restartRequiredCategories[category]; !requiresRestart {
		m.logger.Info("配置已热更新，无需重启应用",
			slog.String("category", category),
		)
		return
	}
	m.RequestRestart("config_changed:" + category)
}

// Shutdown 停止管理器和当前 App
func (m *AppManager) Shutdown(ctx context.Context) error {
	m.shutdownOnce.Do(func() {
		close(m.shutdownCh)
	})
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.RLock()
	current := m.current
	m.mu.RUnlock()

	if current == nil {
		return nil
	}
	return current.Stop(ctx)
}

func normalizeReason(reason string) string {
	if reason == "" {
		return "manual_restart"
	}
	return reason
}

func (m *AppManager) setApplyState(state, message string) {
	m.mu.Lock()
	m.applyState = state
	m.applyError = message
	m.mu.Unlock()
}
func (m *AppManager) ApplicationStatus() map[string]string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	state := m.applyState
	if state == "" {
		state = "applied"
	}
	addr := ""
	if m.current != nil {
		addr = m.current.Server.Addr
	}
	return map[string]string{"state": state, "error": m.applyError, "listen_address": addr}
}
