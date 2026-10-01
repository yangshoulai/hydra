package upstreamhttp

import (
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	loggerutil "github.com/yangshoulai/hydra/internal/service/logger"
)

// HTTPClient 上游 HTTP 客户端
type HTTPClient struct {
	directClient *http.Client
	proxyClient  *http.Client
	logger       *slog.Logger
	config       *HTTPClientConfig
	configMu     sync.RWMutex // 保护配置与底层客户端的读写
}

// HTTPClientConfig HTTP 客户端配置
type HTTPClientConfig struct {
	RequestTimeout        time.Duration // 请求总超时时间
	ResponseHeaderTimeout time.Duration // 上游响应头超时时间
	UpstreamProxyURL      string        // 上游网络代理地址（http/https/socks5）
	DialTimeout           time.Duration // 连接超时时间
	KeepAlive             time.Duration // Keep-Alive 时长
	MaxIdleConns          int           // 最大空闲连接数
	MaxIdleConnsPerHost   int           // 每个 Host 最大空闲连接数
	MaxConnsPerHost       int           // 每个 Host 最大连接数
	IdleConnTimeout       time.Duration // 空闲连接超时时间
	TLSHandshakeTimeout   time.Duration // TLS 握手超时时间
	ExpectContinueTimeout time.Duration // Expect 100-continue 超时时间
	InsecureSkipVerify    bool          // 是否跳过 TLS 证书验证
}

// DefaultHTTPClientConfig 默认 HTTP 客户端配置
func DefaultHTTPClientConfig() *HTTPClientConfig {
	return &HTTPClientConfig{
		// 流式请求可持续较长时间；默认不设置 http.Client 的总时长截止。
		// 连接与 TLS 阶段仍分别受 DialTimeout / TLSHandshakeTimeout 保护。
		RequestTimeout:        0,
		ResponseHeaderTimeout: 60 * time.Second,
		UpstreamProxyURL:      "",
		DialTimeout:           10 * time.Second,
		KeepAlive:             30 * time.Second,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		MaxConnsPerHost:       100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		InsecureSkipVerify:    false,
	}
}

// NewHTTPClient 创建 HTTP 客户端
func NewHTTPClient(config *HTTPClientConfig, logger *slog.Logger) *HTTPClient {
	// 复制配置以避免外部修改
	configCopy := *config

	return &HTTPClient{
		directClient: newStdHTTPClient(configCopy, logger, ""),
		proxyClient:  newStdHTTPClient(configCopy, logger, configCopy.UpstreamProxyURL),
		logger:       logger,
		config:       &configCopy,
		configMu:     sync.RWMutex{},
	}
}

func newStdHTTPClient(config HTTPClientConfig, logger *slog.Logger, proxyURL string) *http.Client {
	config.UpstreamProxyURL = strings.TrimSpace(proxyURL)
	return &http.Client{
		Transport: buildTransport(config, logger),
		Timeout:   config.RequestTimeout,
		// 渠道鉴权头不能随上游重定向发往其他地址。
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func buildTransport(config HTTPClientConfig, logger *slog.Logger) *http.Transport {
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   config.DialTimeout,
			KeepAlive: config.KeepAlive,
		}).DialContext,
		MaxIdleConns:          config.MaxIdleConns,
		MaxIdleConnsPerHost:   config.MaxIdleConnsPerHost,
		MaxConnsPerHost:       config.MaxConnsPerHost,
		IdleConnTimeout:       config.IdleConnTimeout,
		ResponseHeaderTimeout: config.ResponseHeaderTimeout,
		TLSHandshakeTimeout:   config.TLSHandshakeTimeout,
		ExpectContinueTimeout: config.ExpectContinueTimeout,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: config.InsecureSkipVerify,
		},
	}

	if proxyFunc := buildProxyFunc(config.UpstreamProxyURL, logger); proxyFunc != nil {
		transport.Proxy = proxyFunc
	}
	return transport
}

func buildProxyFunc(proxyURL string, logger *slog.Logger) func(*http.Request) (*url.URL, error) {
	trimmed := strings.TrimSpace(proxyURL)
	if trimmed == "" {
		return nil
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		logger.Warn("网络代理地址无效，已忽略",
			slog.String("proxy_url", loggerutil.SafeURLForLog(trimmed)),
			slog.String("error", err.Error()),
		)
		return nil
	}

	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		logger.Warn("网络代理协议不支持，已忽略",
			slog.String("proxy_url", loggerutil.SafeURLForLog(trimmed)),
			slog.String("scheme", parsed.Scheme),
		)
		return nil
	}

	if parsed.Host == "" {
		logger.Warn("网络代理地址缺少主机信息，已忽略",
			slog.String("proxy_url", loggerutil.SafeURLForLog(trimmed)),
		)
		return nil
	}

	return http.ProxyURL(parsed)
}

// Do 发送 HTTP 请求
func (hc *HTTPClient) Do(req *http.Request, traceID string) (*http.Response, error) {
	return hc.DoWithProxy(req, traceID, true)
}

// DoWithProxy 根据渠道配置决定本次请求是否使用系统代理。
func (hc *HTTPClient) DoWithProxy(req *http.Request, traceID string, useSystemProxy bool) (*http.Response, error) {
	startTime := time.Now()

	// 记录当前配置快照
	hc.configMu.RLock()
	client := hc.directClient
	currentTimeout := hc.config.RequestTimeout
	currentProxyURL := hc.config.UpstreamProxyURL
	if useSystemProxy {
		client = hc.proxyClient
	}
	hc.configMu.RUnlock()
	if client == nil {
		client = http.DefaultClient
	}

	effectiveProxyURL := ""
	if useSystemProxy {
		effectiveProxyURL = strings.TrimSpace(currentProxyURL)
	}
	logURL := loggerutil.SafeURLValueForLog(req.URL)
	logProxyURL := loggerutil.SafeURLForLog(effectiveProxyURL)

	hc.logger.Debug("渠道调用开始",
		slog.String("component", "upstream_http"),
		slog.String("event", "upstream_http.request.started"),
		slog.String("trace_id", traceID),
		slog.String("method", req.Method),
		slog.String("url", logURL),
		slog.Bool("use_system_proxy", useSystemProxy),
		slog.Duration("request_timeout", currentTimeout),
		slog.String("network_proxy_url", logProxyURL),
	)

	resp, err := client.Do(req)

	duration := time.Since(startTime)

	if err != nil {
		hc.logger.Debug("渠道调用异常",
			slog.String("component", "upstream_http"),
			slog.String("event", "upstream_http.request.failed"),
			slog.String("trace_id", traceID),
			slog.String("method", req.Method),
			slog.String("url", logURL),
			slog.Duration("duration", duration),
			slog.Bool("use_system_proxy", useSystemProxy),
			slog.Duration("request_timeout", currentTimeout),
			slog.String("network_proxy_url", logProxyURL),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	hc.logger.Debug("渠道调用完成",
		slog.String("component", "upstream_http"),
		slog.String("event", "upstream_http.request.completed"),
		slog.String("trace_id", traceID),
		slog.String("method", req.Method),
		slog.String("url", logURL),
		slog.Int("status_code", resp.StatusCode),
		slog.Duration("duration", duration),
		slog.Bool("use_system_proxy", useSystemProxy),
		slog.String("network_proxy_url", logProxyURL),
	)

	return resp, nil
}

// Close 关闭客户端(清理连接池)
func (hc *HTTPClient) Close() {
	hc.configMu.RLock()
	directClient := hc.directClient
	proxyClient := hc.proxyClient
	hc.configMu.RUnlock()
	if directClient != nil {
		directClient.CloseIdleConnections()
	}
	if proxyClient != nil && proxyClient != directClient {
		proxyClient.CloseIdleConnections()
	}
}

// UpdateRequestTimeout 动态更新请求超时时间
func (hc *HTTPClient) UpdateRequestTimeout(timeout time.Duration) {
	hc.configMu.Lock()
	oldTimeout := hc.config.RequestTimeout
	oldDirectClient := hc.directClient
	oldProxyClient := hc.proxyClient
	hc.config.RequestTimeout = timeout
	hc.directClient = newStdHTTPClient(*hc.config, hc.logger, "")
	hc.proxyClient = newStdHTTPClient(*hc.config, hc.logger, hc.config.UpstreamProxyURL)
	hc.configMu.Unlock()

	if oldDirectClient != nil {
		oldDirectClient.CloseIdleConnections()
	}
	if oldProxyClient != nil && oldProxyClient != oldDirectClient {
		oldProxyClient.CloseIdleConnections()
	}

	hc.logger.Info("HTTP客户端超时时间已更新",
		slog.Duration("old_timeout", oldTimeout),
		slog.Duration("new_timeout", timeout),
	)
}

// UpdateResponseHeaderTimeout 动态更新上游响应头等待上限。
// 它只约束上游开始响应，不限制已经持续输出数据的流式响应。
func (hc *HTTPClient) UpdateResponseHeaderTimeout(timeout time.Duration) {
	hc.configMu.Lock()
	oldTimeout := hc.config.ResponseHeaderTimeout
	oldDirectClient := hc.directClient
	oldProxyClient := hc.proxyClient
	hc.config.ResponseHeaderTimeout = timeout
	hc.directClient = newStdHTTPClient(*hc.config, hc.logger, "")
	hc.proxyClient = newStdHTTPClient(*hc.config, hc.logger, hc.config.UpstreamProxyURL)
	hc.configMu.Unlock()

	if oldDirectClient != nil {
		oldDirectClient.CloseIdleConnections()
	}
	if oldProxyClient != nil && oldProxyClient != oldDirectClient {
		oldProxyClient.CloseIdleConnections()
	}

	hc.logger.Info("HTTP客户端响应头超时时间已更新",
		slog.Duration("old_timeout", oldTimeout),
		slog.Duration("new_timeout", timeout),
	)
}

// UpdateUpstreamProxyURL 动态更新上游网络代理地址
func (hc *HTTPClient) UpdateUpstreamProxyURL(proxyURL string) {
	hc.configMu.Lock()
	oldProxyURL := hc.config.UpstreamProxyURL
	oldDirectClient := hc.directClient
	oldProxyClient := hc.proxyClient
	hc.config.UpstreamProxyURL = strings.TrimSpace(proxyURL)
	hc.directClient = newStdHTTPClient(*hc.config, hc.logger, "")
	hc.proxyClient = newStdHTTPClient(*hc.config, hc.logger, hc.config.UpstreamProxyURL)
	hc.configMu.Unlock()

	if oldDirectClient != nil {
		oldDirectClient.CloseIdleConnections()
	}
	if oldProxyClient != nil && oldProxyClient != oldDirectClient {
		oldProxyClient.CloseIdleConnections()
	}

	hc.logger.Info("HTTP客户端网络代理已更新",
		slog.String("old_proxy_url", loggerutil.SafeURLForLog(oldProxyURL)),
		slog.String("new_proxy_url", loggerutil.SafeURLForLog(proxyURL)),
	)
}

// ApplyUserAgent 统一设置请求 User-Agent。
func ApplyUserAgent(req *http.Request, userAgent string) {
	normalized := strings.TrimSpace(userAgent)
	if normalized == "" {
		normalized = models.DefaultModelTestUserAgent
	}
	req.Header.Set("User-Agent", normalized)
}

// ApplyJSONHeaders 为 JSON 接口设置通用头。
func ApplyJSONHeaders(req *http.Request, userAgent string) {
	req.Header.Set("Accept", "application/json")
	ApplyUserAgent(req, userAgent)
}

// UpdateProxyConfig 一次替换完整配置，避免单批配置重复创建连接池。
func (hc *HTTPClient) UpdateProxyConfig(timeout, headerTimeout time.Duration, proxyURL string) {
	hc.configMu.Lock()
	proxyURL = strings.TrimSpace(proxyURL)
	if hc.config.RequestTimeout == timeout && hc.config.ResponseHeaderTimeout == headerTimeout && hc.config.UpstreamProxyURL == proxyURL {
		hc.configMu.Unlock()
		return
	}
	oldDirect, oldProxy := hc.directClient, hc.proxyClient
	hc.config.RequestTimeout, hc.config.ResponseHeaderTimeout, hc.config.UpstreamProxyURL = timeout, headerTimeout, proxyURL
	hc.directClient = newStdHTTPClient(*hc.config, hc.logger, "")
	hc.proxyClient = newStdHTTPClient(*hc.config, hc.logger, proxyURL)
	hc.configMu.Unlock()
	if oldDirect != nil {
		oldDirect.CloseIdleConnections()
	}
	if oldProxy != nil && oldProxy != oldDirect {
		oldProxy.CloseIdleConnections()
	}
}
