package config

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
)

// SettingService 系统设置服务
type SettingService struct {
	logger            *slog.Logger
	systemSettingRepo *repository.SystemSettingRepository
	mutationMu        sync.Mutex
	cacheMu           sync.RWMutex
	fullSnapshot      map[string]string
	cache             sync.Map // 设置缓存
	cacheTTL          time.Duration
	notifier          *ConfigNotifier // 配置变更通知器
}

type SettingValidationError struct {
	message string
}

func (e *SettingValidationError) Error() string {
	return e.message
}

type SettingConflictError struct {
	message string
}

func (e *SettingConflictError) Error() string {
	return e.message
}

type ProxyRateLimitConfig struct {
	Enabled     bool
	GlobalRPS   int
	GlobalBurst int
	TokenRPS    int
	TokenBurst  int
}

type NonStreamKeepaliveConfig struct {
	Enabled    bool
	FirstDelay time.Duration
	Interval   time.Duration
}

// ModelTestClientHeaderProfile 描述模型测试时可选附加的一组客户端请求头。
type ModelTestClientHeaderProfile struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Headers map[string]string `json:"headers"`
}

// NewSettingService 创建系统设置服务
func NewSettingService(logger *slog.Logger, systemSettingRepo *repository.SystemSettingRepository) *SettingService {
	return &SettingService{
		logger:            logger,
		systemSettingRepo: systemSettingRepo,
		cacheTTL:          0, // 0 表示无 TTL；配置变更由 Set 主动更新缓存并通知监听器
		notifier:          NewConfigNotifier(),
	}
}

// RegisterListener 注册配置变更监听器
func (s *SettingService) RegisterListener(listener ConfigListener) {
	s.notifier.Register(listener)
}

// cachedSetting 缓存的设置项
type cachedSetting struct {
	value     string
	expiresAt time.Time
}

func (s *SettingService) cacheExpiresAt() time.Time {
	if s.cacheTTL <= 0 {
		return time.Time{}
	}
	return time.Now().Add(s.cacheTTL)
}

// GetString 获取字符串类型的设置
func (s *SettingService) GetString(ctx context.Context, key string, defaultValue string) string {
	value, err := s.get(ctx, key)
	if err != nil || value == "" {
		return defaultValue
	}
	return value
}

// GetInt 获取整数类型的设置
func (s *SettingService) GetInt(ctx context.Context, key string, defaultValue int) int {
	value, err := s.get(ctx, key)
	if err != nil || value == "" {
		return defaultValue
	}

	intValue, err := strconv.Atoi(value)
	if err != nil {
		s.logger.Warn("解析整数设置失败",
			slog.String("key", key),
			slog.String("value", value),
			slog.String("error", err.Error()),
		)
		return defaultValue
	}

	return intValue
}

// GetBool 获取布尔类型的设置
func (s *SettingService) GetBool(ctx context.Context, key string, defaultValue bool) bool {
	value, err := s.get(ctx, key)
	if err != nil || value == "" {
		return defaultValue
	}

	boolValue, err := strconv.ParseBool(value)
	if err != nil {
		s.logger.Warn("解析布尔设置失败",
			slog.String("key", key),
			slog.String("value", value),
			slog.String("error", err.Error()),
		)
		return defaultValue
	}

	return boolValue
}

// GetDuration 获取时间间隔类型的设置(以秒为单位)
func (s *SettingService) GetDuration(ctx context.Context, key string, defaultValue time.Duration) time.Duration {
	seconds := s.GetInt(ctx, key, int(defaultValue.Seconds()))
	return time.Duration(seconds) * time.Second
}

// get 从缓存或数据库获取设置值
func (s *SettingService) get(ctx context.Context, key string) (string, error) {
	if snapshot, ok := ctx.Value(settingSnapshotKey{}).(map[string]string); ok {
		value, exists := snapshot[key]
		if !exists {
			return "", fmt.Errorf("setting not found: %s", key)
		}
		return value, nil
	}
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	// 尝试从缓存获取
	if cached, ok := s.cache.Load(key); ok {
		cs := cached.(cachedSetting)
		if cs.expiresAt.IsZero() || time.Now().Before(cs.expiresAt) {
			return cs.value, nil
		}
		// 缓存过期,删除
		s.cache.Delete(key)
	}

	// 从数据库获取
	setting, err := s.systemSettingRepo.GetByKey(ctx, key)
	if err != nil {
		s.logger.Error("从数据库获取设置失败",
			slog.String("key", key),
			slog.String("error", err.Error()),
		)
		return "", err
	}

	if setting == nil {
		return "", fmt.Errorf("setting not found: %s", key)
	}

	// 更新缓存
	s.cache.Store(key, cachedSetting{
		value:     setting.Value,
		expiresAt: s.cacheExpiresAt(),
	})

	return setting.Value, nil
}

type settingSnapshotKey struct{}

// Snapshot 将一组读取固定在同一配置版本，避免跨字段读取混合值。
func (s *SettingService) Snapshot(ctx context.Context) context.Context {
	if _, ok := ctx.Value(settingSnapshotKey{}).(map[string]string); ok {
		return ctx
	}
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if s.fullSnapshot == nil {
		rows, err := s.systemSettingRepo.GetAll(ctx)
		if err != nil {
			return ctx
		}
		values := make(map[string]string, len(rows))
		for _, row := range rows {
			values[row.Key] = row.Value
		}
		s.fullSnapshot = values
	}
	return context.WithValue(ctx, settingSnapshotKey{}, s.fullSnapshot)
}

func (s *SettingService) Set(ctx context.Context, key, value string) error {
	return s.SetMany(ctx, map[string]string{key: value})
}

// SetMany 校验整批配置、事务提交并一次发布；监听器读取同一快照。
func (s *SettingService) SetMany(ctx context.Context, patch map[string]string) error {
	return s.SetManyWithExpected(ctx, patch, nil)
}
func (s *SettingService) SetManyWithExpected(ctx context.Context, patch, expected map[string]string) error {
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	values := make(map[string]string, len(patch)+1)
	for k, v := range patch {
		values[k] = v
	}
	if v, ok := values[models.SettingLogDebugEnabled]; ok {
		enabled, _ := strconv.ParseBool(v)
		values[models.SettingLogAddSource] = strconv.FormatBool(enabled)
	}
	if err := s.ValidateSettingsPatch(ctx, values); err != nil {
		return err
	}
	s.cacheMu.Lock()
	rows, err := s.systemSettingRepo.GetAll(ctx)
	if err != nil {
		s.cacheMu.Unlock()
		return err
	}
	snapshot := make(map[string]string, len(rows)+len(values))
	for _, row := range rows {
		snapshot[row.Key] = row.Value
	}
	for key, value := range expected {
		if _, editing := values[key]; editing && snapshot[key] != value {
			s.cacheMu.Unlock()
			return &SettingConflictError{message: "配置已被其他页面修改，请刷新后重新编辑：" + key}
		}
	}
	changed := make(map[string]string)
	categories := make(map[string]bool)
	for k, v := range values {
		if snapshot[k] != v {
			changed[k] = v
			categories[s.getDefaultCategory(k)] = true
		}
		snapshot[k] = v
	}
	if len(changed) == 0 {
		s.cacheMu.Unlock()
		return nil
	}
	if err := s.systemSettingRepo.SetMany(ctx, changed); err != nil {
		s.cacheMu.Unlock()
		return err
	}
	s.fullSnapshot = snapshot
	for k, v := range snapshot {
		s.cache.Store(k, cachedSetting{value: v, expiresAt: s.cacheExpiresAt()})
	}
	s.cacheMu.Unlock()
	names := make([]string, 0, len(categories))
	for category := range categories {
		names = append(names, category)
	}
	sort.Strings(names)
	notifyCtx := context.WithValue(context.WithoutCancel(ctx), settingSnapshotKey{}, snapshot)
	for _, category := range names {
		s.notifier.Notify(notifyCtx, category)
	}
	s.logger.Info("配置已整体提交", slog.Int("changed_count", len(changed)))
	return nil
}

// getDefaultCategory 根据配置键推导通知分类
func (s *SettingService) getDefaultCategory(key string) string {
	switch {
	case key == models.SettingServerPort ||
		key == models.SettingServerReadTimeout ||
		key == models.SettingServerWriteTimeout ||
		key == models.SettingServerMaxHeaderBytes:
		return "server"
	case key == models.SettingSecurityJWTSecret:
		return "security"
	case key == models.SettingCircuitBreakerFailureThreshold ||
		key == models.SettingCircuitBreakerCoolingDuration:
		return "circuit_breaker"
	case key == models.SettingLogRetentionDays ||
		key == models.SettingLogDebugEnabled ||
		key == models.SettingLogFormat ||
		key == models.SettingLogAddSource ||
		key == models.SettingLogFileEnabled ||
		key == models.SettingLogFileMaxSize ||
		key == models.SettingLogFileMaxBackups ||
		key == models.SettingLogFileMaxAge ||
		key == models.SettingLogFileCompress:
		return "logging"
	case key == models.SettingProxySessionAffinityEnabled || key == models.SettingProxySessionAffinityTTL || key == models.SettingProxyRequestTimeout ||
		key == models.SettingProxyTotalTimeout ||
		key == models.SettingProxyUpstreamHeaderTimeout ||
		key == models.SettingProxyStreamIdleTimeout ||
		key == models.SettingProxyKeepaliveInterval ||
		key == models.SettingProxyNonStreamKeepaliveEnabled ||
		key == models.SettingProxyNonStreamKeepaliveDelay ||
		key == models.SettingProxyNonStreamKeepaliveInterval ||
		key == models.SettingProxyNetworkURL ||
		key == models.SettingProxyMaxRetry ||
		key == models.SettingProxyLoadBalanceStrategy ||
		key == models.SettingProxyMaxBodyBytes ||
		key == models.SettingProxyMaxResponseBytes ||
		key == models.SettingProxyRateLimitEnabled ||
		key == models.SettingProxyRateLimitGlobalRPS ||
		key == models.SettingProxyRateLimitGlobalBurst ||
		key == models.SettingProxyRateLimitTokenRPS ||
		key == models.SettingProxyRateLimitTokenBurst:
		return "proxy"
	case key == models.SettingModelTestPrompt ||
		key == models.SettingModelTestUserAgent ||
		key == models.SettingModelTestClientHeaderProfiles:
		return "model_test"
	case key == models.SettingModelCatalogAutoSync ||
		key == models.SettingModelCatalogSyncInterval ||
		key == models.SettingModelCatalogSourceURL:
		return "model_catalog"
	case key == models.SettingMetricsEnabled || key == models.SettingMetricsToken:
		return "metrics"
	case key == models.SettingNotificationEnabled ||
		key == models.SettingNotificationChannel ||
		key == models.SettingNotificationEvents ||
		key == models.SettingNotificationTelegramBotToken ||
		key == models.SettingNotificationTelegramChatID ||
		key == models.SettingNotificationWebhookURL ||
		key == models.SettingNotificationWebhookFormat ||
		key == models.SettingNotificationWebhookSecret:
		return "notification"
	default:
		return "unknown"
	}
}

// GetCircuitBreakerConfig 获取熔断器配置
func (s *SettingService) GetCircuitBreakerConfig(ctx context.Context) (failureThreshold int, coolingDuration time.Duration) {
	ctx = s.Snapshot(ctx)
	failureThreshold = s.GetInt(ctx, models.SettingCircuitBreakerFailureThreshold, 3)
	coolingDuration = s.GetDuration(ctx, models.SettingCircuitBreakerCoolingDuration, 5*time.Minute)
	return
}

// GetProxyConfig 获取代理配置（超时/网络代理/重试/历史负载策略）
func (s *SettingService) GetProxyConfig(ctx context.Context) (requestTimeout time.Duration, totalTimeout time.Duration, upstreamHeaderTimeout time.Duration, streamIdleTimeout time.Duration, keepaliveInterval time.Duration, networkProxyURL string, maxRetry int, loadBalanceStrategy string) {
	ctx = s.Snapshot(ctx)
	requestTimeoutSeconds := s.GetInt(ctx, models.SettingProxyRequestTimeout, 0)
	if requestTimeoutSeconds < 0 {
		requestTimeoutSeconds = 0
	}
	requestTimeout = time.Duration(requestTimeoutSeconds) * time.Second

	totalTimeoutSeconds := s.GetInt(ctx, models.SettingProxyTotalTimeout, models.DefaultProxyTotalTimeoutSeconds)
	if totalTimeoutSeconds < 0 {
		totalTimeoutSeconds = 0
	}
	if totalTimeoutSeconds > 3600 {
		totalTimeoutSeconds = 3600
	}
	totalTimeout = time.Duration(totalTimeoutSeconds) * time.Second

	upstreamHeaderTimeoutSeconds := s.GetInt(ctx, models.SettingProxyUpstreamHeaderTimeout, models.DefaultProxyUpstreamHeaderTimeoutSeconds)
	if upstreamHeaderTimeoutSeconds < 0 {
		upstreamHeaderTimeoutSeconds = 0
	}
	if upstreamHeaderTimeoutSeconds > 3600 {
		upstreamHeaderTimeoutSeconds = 3600
	}
	upstreamHeaderTimeout = time.Duration(upstreamHeaderTimeoutSeconds) * time.Second

	streamIdleTimeoutSeconds := s.GetInt(ctx, models.SettingProxyStreamIdleTimeout, models.DefaultProxyStreamIdleTimeoutSeconds)
	if streamIdleTimeoutSeconds < 0 {
		streamIdleTimeoutSeconds = 0
	}
	if streamIdleTimeoutSeconds > 3600 {
		streamIdleTimeoutSeconds = 3600
	}
	streamIdleTimeout = time.Duration(streamIdleTimeoutSeconds) * time.Second

	keepaliveSeconds := s.GetInt(ctx, models.SettingProxyKeepaliveInterval, 0)
	if keepaliveSeconds < 0 {
		keepaliveSeconds = 0
	}
	if keepaliveSeconds > 120 {
		keepaliveSeconds = 120
	}
	keepaliveInterval = time.Duration(keepaliveSeconds) * time.Second

	networkProxyURL = s.GetString(ctx, models.SettingProxyNetworkURL, "")
	maxRetry = s.GetInt(ctx, models.SettingProxyMaxRetry, 3)
	if maxRetry < 0 {
		maxRetry = 0
	}
	if maxRetry > 10 {
		maxRetry = 10
	}
	loadBalanceStrategy = normalizeProxyLoadBalanceStrategy(
		s.GetString(ctx, models.SettingProxyLoadBalanceStrategy, models.ProxyLoadBalanceStrategyWeightedRandom),
	)
	return
}

// GetNonStreamKeepaliveConfig 获取非流式响应保活配置。
// 非流式保活通过写出 JSON whitespace 维持下游连接，默认关闭。
func (s *SettingService) GetNonStreamKeepaliveConfig(ctx context.Context) NonStreamKeepaliveConfig {
	ctx = s.Snapshot(ctx)
	firstDelaySeconds := s.GetInt(ctx, models.SettingProxyNonStreamKeepaliveDelay, models.DefaultProxyNonStreamKeepaliveDelaySeconds)
	if firstDelaySeconds < 0 {
		firstDelaySeconds = 0
	}
	if firstDelaySeconds > 120 {
		firstDelaySeconds = 120
	}

	intervalSeconds := s.GetInt(ctx, models.SettingProxyNonStreamKeepaliveInterval, models.DefaultProxyNonStreamKeepaliveIntervalSeconds)
	if intervalSeconds < 0 {
		intervalSeconds = 0
	}
	if intervalSeconds > 120 {
		intervalSeconds = 120
	}

	return NonStreamKeepaliveConfig{
		Enabled:    s.GetBool(ctx, models.SettingProxyNonStreamKeepaliveEnabled, false),
		FirstDelay: time.Duration(firstDelaySeconds) * time.Second,
		Interval:   time.Duration(intervalSeconds) * time.Second,
	}
}

func (s *SettingService) GetJWTSecret(ctx context.Context) string {
	return strings.TrimSpace(s.GetString(ctx, models.SettingSecurityJWTSecret, ""))
}

func (s *SettingService) GetProxyMaxBodyBytes(ctx context.Context) int64 {
	value := s.GetInt(ctx, models.SettingProxyMaxBodyBytes, models.DefaultProxyMaxBodyBytes)
	if value < 0 {
		return int64(models.DefaultProxyMaxBodyBytes)
	}
	return int64(value)
}

func (s *SettingService) GetProxyMaxResponseBytes(ctx context.Context) int64 {
	value := s.GetInt(ctx, models.SettingProxyMaxResponseBytes, models.DefaultProxyMaxResponseBytes)
	if value < 0 {
		return int64(models.DefaultProxyMaxResponseBytes)
	}
	return int64(value)
}

func (s *SettingService) GetProxyRateLimitConfig(ctx context.Context) ProxyRateLimitConfig {
	ctx = s.Snapshot(ctx)
	cfg := ProxyRateLimitConfig{
		Enabled:     s.GetBool(ctx, models.SettingProxyRateLimitEnabled, true),
		GlobalRPS:   s.GetInt(ctx, models.SettingProxyRateLimitGlobalRPS, models.DefaultProxyRateLimitGlobalRPS),
		GlobalBurst: s.GetInt(ctx, models.SettingProxyRateLimitGlobalBurst, models.DefaultProxyRateLimitGlobalBurst),
		TokenRPS:    s.GetInt(ctx, models.SettingProxyRateLimitTokenRPS, models.DefaultProxyRateLimitTokenRPS),
		TokenBurst:  s.GetInt(ctx, models.SettingProxyRateLimitTokenBurst, models.DefaultProxyRateLimitTokenBurst),
	}
	if cfg.GlobalRPS < 0 {
		cfg.GlobalRPS = 0
	}
	if cfg.GlobalBurst < 0 {
		cfg.GlobalBurst = 0
	}
	if cfg.TokenRPS < 0 {
		cfg.TokenRPS = 0
	}
	if cfg.TokenBurst < 0 {
		cfg.TokenBurst = 0
	}
	if cfg.GlobalBurst == 0 && cfg.GlobalRPS > 0 {
		cfg.GlobalBurst = cfg.GlobalRPS
	}
	if cfg.TokenBurst == 0 && cfg.TokenRPS > 0 {
		cfg.TokenBurst = cfg.TokenRPS
	}
	return cfg
}

func (s *SettingService) validateValue(key string, value string) error {
	trimmed := strings.TrimSpace(value)

	switch key {
	case models.SettingProxySessionAffinityEnabled:
		if _, err := strconv.ParseBool(trimmed); err != nil {
			return &SettingValidationError{message: "会话粘滞开关必须是 true 或 false"}
		}
	case models.SettingProxySessionAffinityTTL:
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 60 || n > 86400 {
			return &SettingValidationError{message: "会话有效期必须在 60-86400 秒之间"}
		}
	case models.SettingServerPort:
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1 || n > 65535 {
			return &SettingValidationError{message: "监听端口必须在 1-65535 之间"}
		}
	case models.SettingServerReadTimeout, models.SettingServerWriteTimeout:
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 0 || n > 3600 {
			return &SettingValidationError{message: "服务超时必须在 0-3600 秒之间"}
		}
	case models.SettingServerMaxHeaderBytes:
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1024 || n > 1<<24 {
			return &SettingValidationError{message: "请求头上限必须在 1024-16777216 字节之间"}
		}
	case models.SettingLogRetentionDays, models.SettingLogFileMaxAge:
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1 || n > 3650 {
			return &SettingValidationError{message: "日志保留天数必须在 1-3650 之间"}
		}
	case models.SettingLogFileMaxSize:
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1 || n > 10240 {
			return &SettingValidationError{message: "日志文件大小必须在 1-10240 MiB 之间"}
		}
	case models.SettingLogFileMaxBackups:
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 0 || n > 1000 {
			return &SettingValidationError{message: "日志备份数必须在 0-1000 之间"}
		}
	case models.SettingLogDebugEnabled, models.SettingLogAddSource, models.SettingLogFileEnabled, models.SettingLogFileCompress:
		if _, err := strconv.ParseBool(trimmed); err != nil {
			return &SettingValidationError{message: "开关必须为 true 或 false"}
		}
	case models.SettingSecurityJWTSecret:
		if len(trimmed) < 32 {
			return &SettingValidationError{message: "JWT 签名密钥至少需要 32 个字符"}
		}
	case models.SettingProxyRequestTimeout:
		seconds, err := strconv.Atoi(trimmed)
		if err != nil {
			return &SettingValidationError{message: "代理请求超时必须是 0-300 的整数秒数"}
		}
		if seconds < 0 || seconds > 300 {
			return &SettingValidationError{message: "代理请求超时必须在 0-300 秒之间"}
		}
	case models.SettingProxyTotalTimeout:
		seconds, err := strconv.Atoi(trimmed)
		if err != nil {
			return &SettingValidationError{message: "请求总预算必须是 0-3600 的整数秒数"}
		}
		if seconds < 0 || seconds > 3600 {
			return &SettingValidationError{message: "请求总预算必须在 0-3600 秒之间，0 表示不限制"}
		}
	case models.SettingProxyUpstreamHeaderTimeout,
		models.SettingProxyStreamIdleTimeout:
		seconds, err := strconv.Atoi(trimmed)
		if err != nil {
			return &SettingValidationError{message: "上游超时参数必须是 0-3600 的整数秒数"}
		}
		if seconds < 0 || seconds > 3600 {
			return &SettingValidationError{message: "上游超时参数必须在 0-3600 秒之间"}
		}
	case models.SettingProxyKeepaliveInterval:
		seconds, err := strconv.Atoi(trimmed)
		if err != nil {
			return &SettingValidationError{message: "保活间隔必须是 0-120 的整数秒数"}
		}
		if seconds < 0 || seconds > 120 {
			return &SettingValidationError{message: "保活间隔必须在 0-120 秒之间"}
		}
	case models.SettingProxyNonStreamKeepaliveEnabled:
		if _, err := strconv.ParseBool(trimmed); err != nil {
			return &SettingValidationError{message: "非流式保活开关必须是 true 或 false"}
		}
	case models.SettingProxyNonStreamKeepaliveDelay:
		seconds, err := strconv.Atoi(trimmed)
		if err != nil {
			return &SettingValidationError{message: "非流式首个保活延迟必须是 0-120 的整数秒数"}
		}
		if seconds < 0 || seconds > 120 {
			return &SettingValidationError{message: "非流式首个保活延迟必须在 0-120 秒之间"}
		}
	case models.SettingProxyNonStreamKeepaliveInterval:
		seconds, err := strconv.Atoi(trimmed)
		if err != nil {
			return &SettingValidationError{message: "非流式保活间隔必须是 0-120 的整数秒数"}
		}
		if seconds < 0 || seconds > 120 {
			return &SettingValidationError{message: "非流式保活间隔必须在 0-120 秒之间"}
		}
	case models.SettingProxyLoadBalanceStrategy:
		switch trimmed {
		case models.ProxyLoadBalanceStrategyWeightedRandom, models.ProxyLoadBalanceStrategyRoundRobin:
		default:
			return &SettingValidationError{message: "历史负载策略必须是 weighted_random 或 round_robin"}
		}
	case models.SettingProxyMaxRetry:
		value, err := strconv.Atoi(trimmed)
		if err != nil {
			return &SettingValidationError{message: "最大路由尝试数必须是 0-10 的整数"}
		}
		if value < 0 || value > 10 {
			return &SettingValidationError{message: "最大路由尝试数必须在 0-10 之间"}
		}
	case models.SettingProxyMaxBodyBytes,
		models.SettingProxyMaxResponseBytes:
		bytes, err := strconv.Atoi(trimmed)
		if err != nil {
			return &SettingValidationError{message: "代理请求体大小限制必须是 0-1073741824 的整数"}
		}
		if bytes < 0 || bytes > 1<<30 {
			return &SettingValidationError{message: "代理请求体大小限制必须在 0-1GB 之间，0 表示不限制"}
		}
	case models.SettingProxyRateLimitEnabled:
		if _, err := strconv.ParseBool(trimmed); err != nil {
			return &SettingValidationError{message: "限流开关必须是 true 或 false"}
		}
	case models.SettingProxyRateLimitGlobalRPS,
		models.SettingProxyRateLimitGlobalBurst,
		models.SettingProxyRateLimitTokenRPS,
		models.SettingProxyRateLimitTokenBurst:
		value, err := strconv.Atoi(trimmed)
		if err != nil {
			return &SettingValidationError{message: "限流参数必须是 0-100000 的整数"}
		}
		if value < 0 || value > 100000 {
			return &SettingValidationError{message: "限流参数必须在 0-100000 之间，0 表示不限制"}
		}
	case models.SettingLogFormat:
		switch strings.ToLower(trimmed) {
		case models.LogFormatText, models.LogFormatJSON:
		default:
			return &SettingValidationError{message: "日志格式必须是 text 或 json"}
		}
	case models.SettingMetricsEnabled:
		if _, err := strconv.ParseBool(trimmed); err != nil {
			return &SettingValidationError{message: "指标开关必须是 true 或 false"}
		}
	case models.SettingMetricsToken:
		if strings.ContainsAny(trimmed, " \t\r\n") {
			return &SettingValidationError{message: "指标访问令牌不能包含空白字符"}
		}
	case models.SettingNotificationEnabled:
		if _, err := strconv.ParseBool(trimmed); err != nil {
			return &SettingValidationError{message: "通知总开关必须是 true 或 false"}
		}
	case models.SettingNotificationChannel:
		if trimmed != "" && trimmed != models.NotificationChannelTelegram && trimmed != models.NotificationChannelWebhook {
			return &SettingValidationError{message: "通知渠道仅支持 telegram 或 webhook"}
		}
	case models.SettingNotificationWebhookURL:
		if trimmed != "" {
			parsed, err := url.Parse(trimmed)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return &SettingValidationError{message: "Webhook 地址必须是有效的 http(s) 地址"}
			}
		}
	case models.SettingNotificationWebhookFormat:
		switch trimmed {
		case "", models.WebhookFormatGeneric, models.WebhookFormatFeishu, models.WebhookFormatWeCom, models.WebhookFormatDingTalk:
		default:
			return &SettingValidationError{message: "Webhook 格式必须是 generic / feishu / wecom / dingtalk"}
		}
	case models.SettingNotificationWebhookSecret:
		if strings.ContainsAny(trimmed, " \t\r\n") {
			return &SettingValidationError{message: "Webhook 签名密钥不能包含空白字符"}
		}
	case models.SettingNotificationEvents:
		if err := validateNotificationEvents(trimmed); err != nil {
			return err
		}
	case models.SettingNotificationTelegramBotToken:
		if strings.ContainsAny(trimmed, " \t\r\n") {
			return &SettingValidationError{message: "Telegram Bot Token 不能包含空白字符"}
		}
	case models.SettingNotificationTelegramChatID:
		if strings.ContainsAny(trimmed, " \t\r\n") {
			return &SettingValidationError{message: "Telegram Chat ID 不能包含空白字符"}
		}
	case models.SettingModelTestClientHeaderProfiles:
		if err := validateModelTestClientHeaderProfiles(trimmed); err != nil {
			return err
		}
	case models.SettingModelCatalogAutoSync:
		if _, err := strconv.ParseBool(trimmed); err != nil {
			return &SettingValidationError{message: "模型库自动同步开关必须是 true 或 false"}
		}
	case models.SettingModelCatalogSyncInterval:
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1 || n > 720 {
			return &SettingValidationError{message: "模型库同步间隔必须在 1-720 小时之间"}
		}
	case models.SettingModelCatalogSourceURL:
		parsed, err := url.Parse(trimmed)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return &SettingValidationError{message: "模型库数据源必须是有效的 http(s) 地址"}
		}
	}

	return nil
}

func validateNotificationEvents(value string) error {
	var events []string
	if strings.TrimSpace(value) == "" {
		events = []string{}
	} else if err := json.Unmarshal([]byte(value), &events); err != nil {
		return &SettingValidationError{message: "通知发送配置必须是 JSON 字符串数组"}
	}

	supportedEvents := make(map[string]bool, len(models.SupportedNotificationEvents))
	for _, event := range models.SupportedNotificationEvents {
		supportedEvents[event] = true
	}
	for _, event := range events {
		if !supportedEvents[event] {
			return &SettingValidationError{message: "通知发送配置包含不支持的事件：" + event}
		}
	}
	return nil
}

func validateModelTestClientHeaderProfiles(value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	profiles, err := parseModelTestClientHeaderProfiles(value)
	if err != nil {
		return &SettingValidationError{message: "模型测试客户端请求头配置必须是 JSON 数组"}
	}
	if len(profiles) > 20 {
		return &SettingValidationError{message: "模型测试客户端请求头配置最多支持 20 个档案"}
	}
	seen := map[string]bool{}
	for _, profile := range profiles {
		if strings.TrimSpace(profile.ID) == "" {
			return &SettingValidationError{message: "模型测试客户端请求头配置的 id 不能为空"}
		}
		if strings.TrimSpace(profile.Name) == "" {
			return &SettingValidationError{message: "模型测试客户端请求头配置的 name 不能为空"}
		}
		if seen[profile.ID] {
			return &SettingValidationError{message: "模型测试客户端请求头配置的 id 不能重复：" + profile.ID}
		}
		seen[profile.ID] = true
		if len(profile.Headers) > 30 {
			return &SettingValidationError{message: "单个模型测试客户端请求头档案最多支持 30 个请求头"}
		}
		for key, val := range profile.Headers {
			if !isValidHeaderName(key) {
				return &SettingValidationError{message: "非法的请求头名称：" + key}
			}
			if isProtectedModelTestHeader(key) {
				return &SettingValidationError{message: "模型测试客户端请求头不允许配置受保护字段：" + key}
			}
			if len(val) > 2000 {
				return &SettingValidationError{message: "模型测试客户端请求头值过长：" + key}
			}
			if strings.ContainsAny(val, "\r\n") {
				return &SettingValidationError{message: "模型测试客户端请求头值不能包含换行：" + key}
			}
		}
	}
	return nil
}

func parseModelTestClientHeaderProfiles(value string) ([]ModelTestClientHeaderProfile, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var profiles []ModelTestClientHeaderProfile
	if err := json.Unmarshal([]byte(value), &profiles); err != nil {
		return nil, err
	}
	for i := range profiles {
		profiles[i].ID = strings.TrimSpace(profiles[i].ID)
		profiles[i].Name = strings.TrimSpace(profiles[i].Name)
		if profiles[i].Headers == nil {
			profiles[i].Headers = map[string]string{}
		}
		normalizedHeaders := make(map[string]string, len(profiles[i].Headers))
		for key, value := range profiles[i].Headers {
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			normalizedHeaders[key] = strings.TrimSpace(value)
		}
		profiles[i].Headers = normalizedHeaders
	}
	return profiles, nil
}

func isValidHeaderName(name string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", r):
		default:
			return false
		}
	}
	return true
}

func isProtectedModelTestHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization",
		"x-api-key",
		"x-goog-api-key",
		"cookie",
		"set-cookie",
		"content-type",
		"content-length",
		"host":
		return true
	default:
		return false
	}
}

func safeSettingValueForLog(key, value string) string {
	switch key {
	case models.SettingSecurityJWTSecret,
		models.SettingNotificationTelegramBotToken,
		models.SettingNotificationWebhookSecret,
		models.SettingNotificationWebhookURL,
		models.SettingMetricsToken,
		models.SettingModelTestClientHeaderProfiles:
		if strings.TrimSpace(value) == "" {
			return ""
		}
		return "***"
	default:
		return value
	}
}

func normalizeProxyLoadBalanceStrategy(value string) string {
	switch strings.TrimSpace(value) {
	case models.ProxyLoadBalanceStrategyRoundRobin:
		return models.ProxyLoadBalanceStrategyRoundRobin
	default:
		return models.ProxyLoadBalanceStrategyWeightedRandom
	}
}

func (s *SettingService) ValidateSettingsPatch(ctx context.Context, patch map[string]string) error {
	if len(patch) == 0 {
		return nil
	}

	for key, value := range patch {
		if err := s.validateValue(key, value); err != nil {
			return err
		}
	}

	nonStreamKeepalive := s.GetNonStreamKeepaliveConfig(ctx)
	if value, ok := patch[models.SettingProxyNonStreamKeepaliveEnabled]; ok {
		enabled, parseErr := strconv.ParseBool(strings.TrimSpace(value))
		if parseErr != nil {
			return &SettingValidationError{message: "非流式保活开关必须是 true 或 false"}
		}
		nonStreamKeepalive.Enabled = enabled
	}
	if value, ok := patch[models.SettingProxyNonStreamKeepaliveDelay]; ok {
		seconds, parseErr := strconv.Atoi(strings.TrimSpace(value))
		if parseErr != nil {
			return &SettingValidationError{message: "非流式首个保活延迟必须是 0-120 的整数秒数"}
		}
		nonStreamKeepalive.FirstDelay = time.Duration(seconds) * time.Second
	}
	if value, ok := patch[models.SettingProxyNonStreamKeepaliveInterval]; ok {
		seconds, parseErr := strconv.Atoi(strings.TrimSpace(value))
		if parseErr != nil {
			return &SettingValidationError{message: "非流式保活间隔必须是 0-120 的整数秒数"}
		}
		nonStreamKeepalive.Interval = time.Duration(seconds) * time.Second
	}
	if nonStreamKeepalive.Enabled && nonStreamKeepalive.FirstDelay <= 0 {
		return &SettingConflictError{message: "启用非流式保活时，首个保活延迟必须大于 0 秒"}
	}
	if nonStreamKeepalive.Enabled && nonStreamKeepalive.Interval <= 0 {
		return &SettingConflictError{message: "启用非流式保活时，保活间隔必须大于 0 秒"}
	}

	return nil
}

// GetEffectiveLogLevel 获取实际生效的日志级别
// 规则：log_debug_enabled 是唯一的日志级别开关，开启时输出 debug，否则 info。
func (s *SettingService) GetEffectiveLogLevel(ctx context.Context) string {
	if s.GetBool(ctx, models.SettingLogDebugEnabled, false) {
		return "debug"
	}
	return "info"
}

// GetLogFormat 获取日志输出格式。默认 text，json 用于日志平台采集。
func (s *SettingService) GetLogFormat(ctx context.Context) string {
	format := strings.ToLower(strings.TrimSpace(s.GetString(ctx, models.SettingLogFormat, models.LogFormatText)))
	switch format {
	case models.LogFormatJSON:
		return models.LogFormatJSON
	default:
		return models.LogFormatText
	}
}

// GetModelTestClientHeaderProfiles 获取模型测试客户端请求头配置档案。
func (s *SettingService) GetModelTestClientHeaderProfiles(ctx context.Context) []ModelTestClientHeaderProfile {
	value := s.GetString(ctx, models.SettingModelTestClientHeaderProfiles, "[]")
	profiles, err := parseModelTestClientHeaderProfiles(value)
	if err != nil {
		s.logger.Warn("解析模型测试客户端请求头配置失败",
			slog.String("error", err.Error()),
		)
		return nil
	}
	return profiles
}

// GetModelTestClientHeaderProfile 根据 id 获取模型测试客户端请求头配置档案。
func (s *SettingService) GetModelTestClientHeaderProfile(ctx context.Context, id string) (*ModelTestClientHeaderProfile, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, true
	}
	for _, profile := range s.GetModelTestClientHeaderProfiles(ctx) {
		if profile.ID == id {
			copied := profile
			copied.Headers = make(map[string]string, len(profile.Headers))
			for key, value := range profile.Headers {
				copied.Headers[key] = value
			}
			return &copied, true
		}
	}
	return nil, false
}

// GetModelTestPrompt 获取模型测试默认提示词
func (s *SettingService) GetModelTestPrompt(ctx context.Context) string {
	value := strings.TrimSpace(s.GetString(ctx, models.SettingModelTestPrompt, ""))
	if value != "" {
		return value
	}
	return "Hi"
}

// GetModelTestUserAgent 获取模型测试相关请求统一使用的 User-Agent。
func (s *SettingService) GetModelTestUserAgent(ctx context.Context) string {
	value := strings.TrimSpace(s.GetString(ctx, models.SettingModelTestUserAgent, ""))
	if value != "" {
		return value
	}
	return models.DefaultModelTestUserAgent
}

// GetServerConfig 获取服务启动配置
func (s *SettingService) GetServerConfig(ctx context.Context) (port int, readTimeout time.Duration, writeTimeout time.Duration, maxHeaderBytes int) {
	ctx = s.Snapshot(ctx)
	port = s.GetInt(ctx, models.SettingServerPort, 8080)
	readTimeout = s.GetDuration(ctx, models.SettingServerReadTimeout, 120*time.Second)
	writeTimeout = s.GetDuration(ctx, models.SettingServerWriteTimeout, 0)
	maxHeaderBytes = s.GetInt(ctx, models.SettingServerMaxHeaderBytes, 1<<20)
	return
}

// ApplicationStatus 供管理页查看保存后是否完成运行时应用。
func (s *SettingService) ApplicationStatus() map[string]string {
	for _, listener := range s.notifier.listeners {
		if provider, ok := listener.(interface{ ApplicationStatus() map[string]string }); ok {
			return provider.ApplicationStatus()
		}
	}
	return map[string]string{"state": "applied"}
}

func (s *SettingService) RestoreLastRevision(ctx context.Context) error {
	row, err := s.systemSettingRepo.LastRevision(ctx)
	if err != nil {
		return err
	}
	if row == nil {
		return &SettingConflictError{message: "尚无可恢复的配置批次"}
	}
	var before, after map[string]string
	if err := json.Unmarshal([]byte(row.BeforeJSON), &before); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(row.AfterJSON), &after); err != nil {
		return err
	}
	return s.SetManyWithExpected(ctx, before, after)
}
