package proxy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"github.com/yangshoulai/hydra/internal/service/circuit"
	configService "github.com/yangshoulai/hydra/internal/service/config"
	loggerService "github.com/yangshoulai/hydra/internal/service/logger"
	"github.com/yangshoulai/hydra/internal/service/metrics"
	notificationService "github.com/yangshoulai/hydra/internal/service/notification"
	"github.com/yangshoulai/hydra/internal/service/pricing"
	"github.com/yangshoulai/hydra/internal/service/quota"
	"github.com/yangshoulai/hydra/internal/service/requestlogfile"
)

// 失败阶段标识，写入 proxyCtx.LastFailureStage 便于日志聚合排障。
const (
	stageRoute              = "route"
	stageStreamForward      = "stream_forward"
	stageNonStreamRead      = "non_stream_read"
	stageNonStreamForward   = "non_stream_forward"
	stageNonStreamKeepalive = "non_stream_keepalive"
	stageRequestTotalBudget = "request_total_budget"
	stageHandleResponse     = "handle_response"
	stageClientCancelled    = "client_cancelled"
)

// clientCancelledStatusCode nginx 惯例：客户端主动关闭连接
const clientCancelledStatusCode = 499

const pendingProxyContextKey = "hydra_pending_proxy_log_context"
const proxyLogFinalizedKey = "hydra_proxy_log_finalized"

// ProxyService 代理服务主逻辑
//
// 请求处理分为五个顺序阶段：
//  1. prepareRequest       解析请求体、校验令牌权限与模型可用性
//  2. routeAndProxy        负载均衡 + 重试循环的外壳
//  3. attemptOnce          单次尝试：构建请求 → 发送 → 响应分发
//  4. handleStreamUpstream / handleNonStreamUpstream   转发、成功统计
//  5. logFinalRequestResult    最终日志汇总（defer 触发）
//
// 设计原则：
//   - 失败归因集中在 tryScheduleRetry + recordFailure，降低控制流复杂度
//   - 仅持久化 token 使用量（异步），其余明细走日志
//   - 客户端主动断开与上游失败严格区分
//
// 代码按职责分布：
//   - proxy_service.go   struct / 构造 / 主入口 / 路由编排 / 配置热更新
//   - proxy_attempt.go   prepare / attempt / stream & non-stream handler / 重试 / 指标
//   - proxy_logging.go   trace 日志 / 请求汇总 / 请求日志持久化
//   - proxy_helpers.go   free-standing 工具函数
type ProxyService struct {
	sessions          *sessionAffinities
	logger            *slog.Logger
	loadBalancer      *LoadBalancer
	requestBuilder    *RequestBuilder
	httpClient        *HTTPClient
	responseForwarder *ResponseForwarder
	failureClassifier *FailureClassifier
	retryCoordinator  *RetryCoordinator
	circuitManager    *circuit.CircuitManager
	channelKeyRepo    *repository.ChannelKeyRepository
	modelConfigRepo   *repository.ChannelModelConfigRepository
	accessTokenRepo   *repository.AccessTokenRepository
	settingService    *configService.SettingService
	runtimeMetrics    *metrics.RuntimeMetrics
	notifier          *notificationService.Service
	quota             *quota.Manager
	prom              *metrics.Prometheus

	tokenUsageRecorder *TokenUsageRecorder
	priceBook          *pricing.Book
	requestLogRecorder *RequestLogRecorder
	attemptLogStore    requestlogfile.Store

	debugModeEnabled                  atomic.Bool
	streamIdleNanos                   atomic.Int64
	maxResponseBytes                  atomic.Int64
	streamKeepaliveNanos              atomic.Int64
	totalTimeoutNanos                 atomic.Int64
	nonStreamKeepaliveEnabled         atomic.Bool
	nonStreamKeepaliveFirstDelayNanos atomic.Int64
	nonStreamKeepaliveIntervalNanos   atomic.Int64
}

// ProxyServiceConfig 代理服务配置
type ProxyServiceConfig struct {
	MaxRetries                   int
	RetryDelay                   time.Duration
	RequestTimeout               time.Duration
	TotalTimeout                 time.Duration
	UpstreamHeaderTimeout        time.Duration
	StreamIdleTimeout            time.Duration
	StreamKeepaliveInterval      time.Duration
	MaxResponseBytes             int64
	NonStreamKeepaliveEnabled    bool
	NonStreamKeepaliveFirstDelay time.Duration
	NonStreamKeepaliveInterval   time.Duration
	NetworkProxy                 string
	LoadBalanceStrategy          string
}

// =============================================================================
// 生命周期
// =============================================================================

// NewProxyService 创建代理服务
func NewProxyService(
	logger *slog.Logger,
	channelRepo *repository.ChannelRepository,
	channelKeyRepo *repository.ChannelKeyRepository,
	modelConfigRepo *repository.ChannelModelConfigRepository,
	accessTokenRepo *repository.AccessTokenRepository,
	circuitManager *circuit.CircuitManager,
	config *ProxyServiceConfig,
	settingService *configService.SettingService,
	runtimeMetrics *metrics.RuntimeMetrics,
	requestLogRecorder *RequestLogRecorder,
) *ProxyService {
	httpClientConfig := DefaultHTTPClientConfig()
	httpClientConfig.RequestTimeout = config.RequestTimeout
	httpClientConfig.ResponseHeaderTimeout = config.UpstreamHeaderTimeout
	httpClientConfig.UpstreamProxyURL = config.NetworkProxy

	retryDelay := 500 * time.Millisecond
	maxRetries := 3
	if config.RetryDelay > 0 {
		retryDelay = config.RetryDelay
	}
	if config.MaxRetries >= 0 {
		maxRetries = config.MaxRetries
	}

	svc := &ProxyService{
		logger:             logger,
		sessions:           newSessionAffinities(),
		loadBalancer:       NewLoadBalancer(logger, channelRepo, circuitManager, config.LoadBalanceStrategy),
		requestBuilder:     NewRequestBuilder(),
		httpClient:         NewHTTPClient(httpClientConfig, logger),
		responseForwarder:  NewResponseForwarder(logger),
		failureClassifier:  NewFailureClassifier(),
		retryCoordinator:   NewRetryCoordinator(logger, maxRetries, retryDelay, nil),
		circuitManager:     circuitManager,
		channelKeyRepo:     channelKeyRepo,
		modelConfigRepo:    modelConfigRepo,
		accessTokenRepo:    accessTokenRepo,
		settingService:     settingService,
		runtimeMetrics:     runtimeMetrics,
		tokenUsageRecorder: NewTokenUsageRecorder(logger, modelConfigRepo, channelKeyRepo, accessTokenRepo, 1024, 4),
		requestLogRecorder: requestLogRecorder,
	}
	svc.debugModeEnabled.Store(settingService.GetBool(context.Background(), models.SettingLogDebugEnabled, false))
	svc.reloadHeaderProfiles(context.Background())
	svc.updateStreamIdleTimeout(config.StreamIdleTimeout)
	svc.updateTotalTimeout(config.TotalTimeout)
	svc.updateMaxResponseBytes(config.MaxResponseBytes)
	svc.updateStreamKeepaliveInterval(config.StreamKeepaliveInterval)
	svc.updateNonStreamKeepaliveConfig(
		config.NonStreamKeepaliveEnabled,
		config.NonStreamKeepaliveFirstDelay,
		config.NonStreamKeepaliveInterval,
	)
	svc.retryCoordinator.SetDebugFn(svc.isDebugModeEnabled)
	return svc
}

// Close 释放异步资源。调用方（如 runtime）应在服务退出前调用。
func (ps *ProxyService) Close() {
	if ps.tokenUsageRecorder != nil {
		ps.tokenUsageRecorder.Close()
	}
	if ps.requestLogRecorder != nil {
		ps.requestLogRecorder.Close()
	}
	if ps.httpClient != nil {
		ps.httpClient.Close()
	}
}

// SetPrometheus 设置 Prometheus 指标注册表（可选）
func (ps *ProxyService) SetPrometheus(prom *metrics.Prometheus) { ps.prom = prom }

// SetQuotaManager 设置令牌配额管理器（可选），用于累计 TPM 与预算消耗
func (ps *ProxyService) SetQuotaManager(manager *quota.Manager) { ps.quota = manager }

// SetNotifier 设置系统通知服务（可选）
func (ps *ProxyService) SetNotifier(notifier *notificationService.Service) { ps.notifier = notifier }

func (ps *ProxyService) SetAttemptLogStore(store requestlogfile.Store) { ps.attemptLogStore = store }

// SetPriceBook 设置模型价格表，用于估算每次调用的费用
func (ps *ProxyService) SetPriceBook(book *pricing.Book) { ps.priceBook = book }

// estimateCost 按统一模型价格估算费用，价格表未设置或未知时返回 nil
func (ps *ProxyService) estimateCost(ctx context.Context, model string, usage *models.TokenUsage) *float64 {
	if ps.priceBook == nil {
		return nil
	}
	return ps.priceBook.Cost(ctx, model, usage)
}
func (ps *ProxyService) AttemptLogStore() requestlogfile.Store { return ps.attemptLogStore }

// RequestLogMiddleware 在鉴权后、限流前建立 Pending 记录。
func (ps *ProxyService) RequestLogMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		traceID := GetTraceIDFromContext(c)
		proxyCtx := NewProxyContext(traceID, "", false, nil, nil)
		proxyCtx.DebugMode = ps.isDebugModeEnabled()
		proxyCtx.RequestHeaders = c.Request.Header.Clone()
		ps.startPendingLog(c, proxyCtx, "")
		ps.captureClientResponse(c, traceID, proxyCtx.DebugMode)
		c.Set(pendingProxyContextKey, proxyCtx)
		defer func() {
			defer closeClientResponseSpool(c)
			panicValue := recover()
			if finalized, _ := c.Get(proxyLogFinalizedKey); finalized != true {
				status := c.Writer.Status()
				if panicValue != nil || !c.Writer.Written() && status == http.StatusOK {
					status = http.StatusInternalServerError
					c.Status(status)
				}
				proxyCtx.LastFailureStage = "middleware"
				ps.logFinalRequestResult(c, proxyCtx, fmt.Errorf("请求在代理处理前终止：HTTP %d", status))
			}
			if panicValue != nil {
				panic(panicValue)
			}
		}()
		c.Next()
	}
}

func closeClientResponseSpool(c *gin.Context) {
	if value, ok := c.Get("hydra_response_spool"); ok {
		if spool, ok := value.(interface{ Close() error }); ok {
			_ = spool.Close()
		}
	}
}

func (ps *ProxyService) startPendingLog(c *gin.Context, proxyCtx *ProxyContext, endpointType string) {
	if ps.requestLogRecorder == nil {
		return
	}
	createdAt := proxyCtx.StartTime
	proxyCtx.PendingLogCreated = ps.requestLogRecorder.StartPending(&models.RequestLog{
		CreatedAt: proxyCtx.StartTime, TraceID: proxyCtx.TraceID, ProcessingStatus: "pending",
		ClientIP: c.ClientIP(), AccessTokenID: getAccessTokenIDFromContext(c),
		AccessTokenName: getAccessTokenNameFromContext(c), Method: c.Request.Method,
		Path: c.Request.URL.Path, EndpointType: endpointType,
	}, &models.RequestLogDetail{
		TraceID: proxyCtx.TraceID, CreatedAt: createdAt,
		RequestHeadersJSON: marshalHeaders(sanitizeHeaders(proxyCtx.RequestHeaders)),
	})
}

func (ps *ProxyService) captureClientResponse(c *gin.Context, traceID string, debugMode bool) {
	if !debugMode || ps.attemptLogStore.Dir == "" {
		return
	}
	if spool, err := ps.attemptLogStore.OpenSpool(traceID, 0, "client"); err == nil {
		c.Writer = &captureResponseWriter{ResponseWriter: c.Writer, spool: spool, logger: ps.logger}
		c.Set("hydra_response_spool", spool)
	} else {
		ps.logger.Warn("创建客户端响应日志失败", slog.String("trace_id", traceID), slog.String("error", err.Error()))
	}
}

// =============================================================================
// 对外 API
// =============================================================================

// ProxyRequest 通用代理请求入口
func (ps *ProxyService) ProxyRequest(c *gin.Context, ep endpoint.Endpoint) (retErr error) {
	traceID := GetTraceIDFromContext(c)
	value, _ := c.Get(pendingProxyContextKey)
	proxyCtx, ok := value.(*ProxyContext)
	if !ok || proxyCtx == nil {
		proxyCtx = NewProxyContext(traceID, "", false, ep, nil)
		proxyCtx.DebugMode = ps.isDebugModeEnabled()
		proxyCtx.RequestHeaders = c.Request.Header.Clone()
		ps.startPendingLog(c, proxyCtx, ep.GetType())
		ps.captureClientResponse(c, traceID, proxyCtx.DebugMode)
		defer closeClientResponseSpool(c)
	}
	proxyCtx.Endpoint = ep
	cancelTotalBudget := ps.applyTotalTimeout(c, proxyCtx)
	defer cancelTotalBudget()
	defer ps.releaseSession(proxyCtx)

	defer func() {
		panicValue := recover()
		if panicValue != nil {
			retErr = fmt.Errorf("代理处理异常")
			c.Status(http.StatusInternalServerError)
		}
		if retErr != nil && !c.Writer.Written() {
			c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{
				"message": "Internal server error", "type": "internal_error", "trace_id": traceID,
			}})
		}
		ps.logFinalRequestResult(c, proxyCtx, retErr)
		c.Set(proxyLogFinalizedKey, true)
		if panicValue != nil {
			panic(panicValue)
		}
	}()

	ps.logTraceInfo(traceID, "接收代理请求",
		slog.String("method", c.Request.Method),
		slog.String("path", c.Request.URL.Path),
		slog.String("endpoint_type", ep.GetType()),
		slog.String("client_ip", c.ClientIP()),
	)

	if retErr = ps.prepareRequest(c, ep, proxyCtx); retErr != nil {
		return retErr
	}

	ps.logTraceInfo(traceID, "模型校验通过，开始路由",
		slog.String("endpoint_type", ep.GetType()),
		slog.String("model", proxyCtx.Model),
		slog.Bool("request_stream", proxyCtx.IsStreamRequest),
	)

	retErr = ps.routeAndProxy(c, proxyCtx)
	return retErr
}

// OnConfigChanged 实现 ConfigListener 接口，响应配置变更
func (ps *ProxyService) OnConfigChanged(ctx context.Context, category string) {
	switch category {
	case "logging":
		ps.reloadLoggingConfig(ctx)
	case "proxy":
		ps.reloadProxyConfig(ctx)
	case "model_test":
		ps.reloadHeaderProfiles(ctx)
	}
}

// =============================================================================
// 阶段 2：路由与重试循环
// =============================================================================

// routeAndProxy 每轮：路由 → 单次尝试；失败可重试则继续。
func (ps *ProxyService) routeAndProxy(c *gin.Context, proxyCtx *ProxyContext) error {
	for {
		if ps.isTotalBudgetExceeded(c, proxyCtx, nil) {
			return ps.finishTotalBudgetExceeded(c, proxyCtx, nil, nil, nil)
		}

		routeResult, routeErr := ps.routeWithSession(c.Request.Context(), proxyCtx)
		if routeErr != nil {
			return ps.handleRouteFailure(c, proxyCtx, routeErr)
		}

		shouldRetry, err := ps.attemptOnce(c, proxyCtx, routeResult)
		if shouldRetry {
			continue
		}
		return err
	}
}

// handleRouteFailure 路由阶段失败（无可用渠道/密钥等）
func (ps *ProxyService) handleRouteFailure(c *gin.Context, proxyCtx *ProxyContext, routeErr error) error {
	ps.logTraceInfo(proxyCtx.TraceID, "路由失败",
		slog.String("model", proxyCtx.Model),
		slog.String("error", routeErr.Error()),
	)
	proxyCtx.LastError = routeErr
	proxyCtx.LastFailureType = FailureTypeNone
	proxyCtx.LastFailureScope = FailureScopeNone
	proxyCtx.LastFailureStage = stageRoute

	if isClientCancelled(c, routeErr) {
		return ps.markClientCancelled(c, proxyCtx, routeErr)
	}
	if ps.isTotalBudgetExceeded(c, proxyCtx, routeErr) {
		return ps.finishTotalBudgetExceeded(c, proxyCtx, nil, nil, routeErr)
	}

	if errors.Is(routeErr, ErrSessionRouteUnavailable) {
		proxyCtx.SessionStatus = "unavailable"
		proxyCtx.SessionReason = routeErr.Error()
		ps.responseForwarder.ForwardErrorResponse(c, http.StatusConflict, routeErr.Error(), proxyCtx.TraceID)
	} else {
		ps.responseForwarder.ForwardErrorResponse(c, http.StatusBadGateway, "model unavailable: "+proxyCtx.Model, proxyCtx.TraceID)
		ps.notifyRouteUnavailable(proxyCtx, routeErr)
	}
	ps.recordRequestMetrics(false, proxyCtx.Model, nil, 0, 0)
	return routeErr
}

// =============================================================================
// 配置热更新
// =============================================================================

func (ps *ProxyService) reloadHeaderProfiles(ctx context.Context) {
	ctx = ps.settingService.Snapshot(ctx)
	ps.requestBuilder.setHeaderProfiles(ps.settingService.GetModelTestUserAgent(ctx), ps.settingService.GetModelTestClientHeaderProfiles(ctx))
}

func (ps *ProxyService) reloadLoggingConfig(ctx context.Context) {
	ps.debugModeEnabled.Store(ps.settingService.GetBool(ctx, models.SettingLogDebugEnabled, false))
	effectiveLogLevel := ps.settingService.GetEffectiveLogLevel(ctx)
	loggerService.SetLogLevel(effectiveLogLevel)
	logFormat := ps.settingService.GetLogFormat(ctx)
	loggerService.SetLogFormat(logFormat)
	addSource := ps.settingService.GetBool(ctx, models.SettingLogAddSource, false)
	loggerService.SetAddSource(addSource)
	loggerService.UpdateFileConfig(ps.settingService.GetBool(ctx, models.SettingLogFileEnabled, true), ps.settingService.GetInt(ctx, models.SettingLogFileMaxSize, 100), ps.settingService.GetInt(ctx, models.SettingLogFileMaxBackups, 10), ps.settingService.GetInt(ctx, models.SettingLogFileMaxAge, 30), ps.settingService.GetBool(ctx, models.SettingLogFileCompress, true))
	ps.logger.Info("代理日志级别已热更新",
		slog.String("effective_log_level", effectiveLogLevel),
		slog.String("log_format", logFormat),
		slog.Bool("debug_mode", ps.debugModeEnabled.Load()),
		slog.Bool("add_source", addSource),
	)
}

func (ps *ProxyService) reloadProxyConfig(ctx context.Context) {
	requestTimeout, totalTimeout, upstreamHeaderTimeout, streamIdleTimeout, keepaliveInterval, networkProxyURL, maxRetry, loadBalanceStrategy := ps.settingService.GetProxyConfig(ctx)
	nonStreamKeepalive := ps.settingService.GetNonStreamKeepaliveConfig(ctx)
	maxBodyBytes := ps.settingService.GetProxyMaxBodyBytes(ctx)
	maxResponseBytes := ps.settingService.GetProxyMaxResponseBytes(ctx)
	rateLimitConfig := ps.settingService.GetProxyRateLimitConfig(ctx)
	retryDelay := 500 * time.Millisecond

	ps.httpClient.UpdateProxyConfig(requestTimeout, upstreamHeaderTimeout, networkProxyURL)
	ps.retryCoordinator.UpdateConfig(maxRetry, retryDelay)
	ps.updateStreamIdleTimeout(streamIdleTimeout)
	ps.updateTotalTimeout(totalTimeout)
	ps.updateMaxResponseBytes(maxResponseBytes)
	ps.updateStreamKeepaliveInterval(keepaliveInterval)
	ps.updateNonStreamKeepaliveConfig(nonStreamKeepalive.Enabled, nonStreamKeepalive.FirstDelay, nonStreamKeepalive.Interval)

	ps.logger.Info("代理服务配置已更新",
		slog.Duration("request_timeout", requestTimeout),
		slog.Duration("total_timeout", totalTimeout),
		slog.Duration("upstream_header_timeout", upstreamHeaderTimeout),
		slog.Duration("stream_idle_timeout", streamIdleTimeout),
		slog.Duration("stream_keepalive_interval", keepaliveInterval),
		slog.Bool("non_stream_keepalive_enabled", nonStreamKeepalive.Enabled),
		slog.Duration("non_stream_keepalive_first_delay", nonStreamKeepalive.FirstDelay),
		slog.Duration("non_stream_keepalive_interval", nonStreamKeepalive.Interval),
		slog.String("network_proxy_url", loggerService.SafeURLForLog(networkProxyURL)),
		slog.Int("max_retry", maxRetry),
		slog.Int("max_route_attempts", maxRouteAttemptsFromSetting(maxRetry)),
		slog.String("route_selection_strategy", "model_config_weighted_random"),
		slog.String("configured_load_balance_strategy", loadBalanceStrategy),
		slog.Int64("max_body_bytes", maxBodyBytes),
		slog.Int64("max_response_bytes", maxResponseBytes),
		slog.Bool("rate_limit_enabled", rateLimitConfig.Enabled),
		slog.Int("rate_limit_global_rps", rateLimitConfig.GlobalRPS),
		slog.Int("rate_limit_token_rps", rateLimitConfig.TokenRPS),
		slog.Duration("retry_delay", retryDelay),
	)
}

func (ps *ProxyService) isDebugModeEnabled() bool {
	return ps.debugModeEnabled.Load()
}

func (ps *ProxyService) updateStreamKeepaliveInterval(interval time.Duration) {
	ps.streamKeepaliveNanos.Store(int64(normalizeStreamKeepaliveInterval(interval)))
}

func (ps *ProxyService) updateStreamIdleTimeout(timeout time.Duration) {
	ps.streamIdleNanos.Store(int64(normalizeStreamIdleTimeout(timeout)))
}

func (ps *ProxyService) updateTotalTimeout(timeout time.Duration) {
	ps.totalTimeoutNanos.Store(int64(normalizeTotalTimeout(timeout)))
}

func (ps *ProxyService) getTotalTimeout() time.Duration {
	return time.Duration(ps.totalTimeoutNanos.Load())
}

func (ps *ProxyService) getStreamIdleTimeout() time.Duration {
	return time.Duration(ps.streamIdleNanos.Load())
}

func (ps *ProxyService) updateMaxResponseBytes(limit int64) {
	if limit < 0 {
		limit = int64(models.DefaultProxyMaxResponseBytes)
	}
	ps.maxResponseBytes.Store(limit)
}

func (ps *ProxyService) getMaxResponseBytes() int64 {
	return ps.maxResponseBytes.Load()
}

func (ps *ProxyService) getStreamKeepaliveInterval() time.Duration {
	return time.Duration(ps.streamKeepaliveNanos.Load())
}

func (ps *ProxyService) updateNonStreamKeepaliveConfig(enabled bool, firstDelay time.Duration, interval time.Duration) {
	ps.nonStreamKeepaliveEnabled.Store(enabled)
	ps.nonStreamKeepaliveFirstDelayNanos.Store(int64(normalizeNonStreamKeepaliveDelay(firstDelay)))
	ps.nonStreamKeepaliveIntervalNanos.Store(int64(normalizeNonStreamKeepaliveInterval(interval)))
}

func (ps *ProxyService) getNonStreamKeepaliveConfig() configService.NonStreamKeepaliveConfig {
	return configService.NonStreamKeepaliveConfig{
		Enabled:    ps.nonStreamKeepaliveEnabled.Load(),
		FirstDelay: time.Duration(ps.nonStreamKeepaliveFirstDelayNanos.Load()),
		Interval:   time.Duration(ps.nonStreamKeepaliveIntervalNanos.Load()),
	}
}

func (ps *ProxyService) GetHTTPClient() *HTTPClient {
	return ps.httpClient
}

func (ps *ProxyService) RecorderErrors() map[string]uint64 {
	result := map[string]uint64{}
	if ps.tokenUsageRecorder != nil {
		result["usage"] = ps.tokenUsageRecorder.dropped.Load()
	}
	if ps.requestLogRecorder != nil {
		result["request_log"] = ps.requestLogRecorder.dropped.Load()
	}
	return result
}

// RecorderQueueStat 异步写入队列水位
type RecorderQueueStat struct {
	Length   int    `json:"length"`
	Capacity int    `json:"capacity"`
	Dropped  uint64 `json:"dropped"`
}

// RecorderQueues 返回异步写入队列的当前水位与累计丢弃数
func (ps *ProxyService) RecorderQueues() map[string]RecorderQueueStat {
	result := map[string]RecorderQueueStat{}
	if ps.tokenUsageRecorder != nil {
		result["usage"] = RecorderQueueStat{Length: len(ps.tokenUsageRecorder.ch), Capacity: cap(ps.tokenUsageRecorder.ch), Dropped: ps.tokenUsageRecorder.dropped.Load()}
	}
	if ps.requestLogRecorder != nil {
		result["request_log"] = RecorderQueueStat{Length: len(ps.requestLogRecorder.ch), Capacity: cap(ps.requestLogRecorder.ch), Dropped: ps.requestLogRecorder.dropped.Load()}
	}
	return result
}

// notifyRouteUnavailable 首次尝试即无可用路由时通知（说明该模型的所有渠道/密钥均不可用）。
// 同一模型 10 分钟内只通知一次。
func (ps *ProxyService) notifyRouteUnavailable(proxyCtx *ProxyContext, routeErr error) {
	if ps.notifier == nil || proxyCtx.RouteAttempts > 0 || !errors.Is(routeErr, ErrNoAvailableRoute) {
		return
	}
	endpointType := ""
	if proxyCtx.Endpoint != nil {
		endpointType = proxyCtx.Endpoint.GetType()
	}
	ps.notifier.NotifyAsync(notificationService.Event{
		Type:        models.NotificationEventRouteUnavailable,
		Title:       "模型当前没有可用路由",
		CreatedAt:   time.Now(),
		DedupKey:    proxyCtx.Model + "|" + endpointType,
		DedupWindow: 10 * time.Minute,
		Fields: []notificationService.Field{
			{Name: "模型", Value: proxyCtx.Model},
			{Name: "端点", Value: endpointType},
			{Name: "原因", Value: "所有渠道、模型配置或密钥均处于停用/熔断/限流状态"},
			{Name: "Trace ID", Value: proxyCtx.TraceID},
		},
	})
}
