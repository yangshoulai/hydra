package proxy

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/service/bodyrules"
	"github.com/yangshoulai/hydra/internal/service/config"
	"github.com/yangshoulai/hydra/internal/service/convert"
	"golang.org/x/net/http/httpguts"
)

// RequestBuilder 代理请求构建器
type RequestBuilder struct {
	// 档案和测试 UA 随系统配置整体替换，转发时仅读取当前快照。
	profiles atomic.Pointer[map[string]map[string]string]
}

// NewRequestBuilder 创建请求构建器
func NewRequestBuilder() *RequestBuilder {
	return &RequestBuilder{}
}

// BuildProxyRequest 构建代理请求
// 将客户端请求转换为上游请求,包括:
// 1. 替换模型名
// 2. 设置正确的 Headers
// 3. 构建请求 Body
func (rb *RequestBuilder) BuildProxyRequest(
	c *gin.Context,
	routeResult *RouteResult,
	ep endpoint.Endpoint,
) (*http.Request, []byte, error) {
	// 读取原始请求 Body
	originalBody, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return nil, nil, err
	}
	// 重置 Body,使其可以再次读取
	c.Request.Body = io.NopCloser(bytes.NewBuffer(originalBody))

	modifiedBody := originalBody

	// 协议转换：请求体转换为上游协议，并改用上游端点的路径与鉴权方式
	requestPath := c.Request.URL.Path
	converter, converting := routeResult.converterFor(ep.GetType())
	if converting {
		upstreamEp, err := endpoint.Get(converter.UpstreamType())
		if err != nil {
			return nil, originalBody, err
		}
		converted, err := converter.ConvertRequest(originalBody, routeResult.ChannelModel)
		if err != nil {
			return nil, originalBody, err
		}
		modifiedBody = converted
		ep = upstreamEp
		requestPath = upstreamEp.GetPath()
	} else if ep.GetType() == endpoint.TypeAnthropicMessages {
		modifiedBody = convert.StripConvertedThinking(originalBody)
	}
	upstreamURL := endpoint.JoinURL(routeResult.Channel.BaseURL, requestPath)
	// 查询参数属于客户端协议（如 ?beta=true），转换后不再适用
	if c.Request.URL.RawQuery != "" && !converting {
		upstreamURL += "?" + c.Request.URL.RawQuery
	}

	// 创建新请求（绑定客户端上下文，客户端断开时可自动取消上游请求）
	req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, upstreamURL, bytes.NewBuffer(modifiedBody))
	if err != nil {
		return nil, originalBody, err
	}

	// 复制必要的 Headers
	defaults := routeResult.Channel.ProxyDefaultHeaders
	if id := routeResult.Channel.ProxyHeaderProfileID; id != nil {
		// 档案删除后不再填充，也不回退到其他档案。
		defaults = nil
		if profiles := rb.profiles.Load(); profiles != nil {
			defaults = (*profiles)[*id]
		}
	}
	rb.copyHeaders(c.Request, req, defaults)
	if converting {
		// 客户端协议专属的头不能带给另一种协议的上游
		for key := range req.Header {
			if lower := strings.ToLower(key); strings.HasPrefix(lower, "anthropic-") || strings.HasPrefix(lower, "openai-") {
				req.Header.Del(key)
			}
		}
		req.Header.Set("Content-Type", "application/json")
	}

	// 使用端点的配置方法设置请求头和请求体
	updatedBody, err := ep.ConfigureRequest(req, routeResult.Key.ChannelKeyValue, routeResult.ChannelModel, modifiedBody)
	if err != nil {
		return nil, originalBody, err
	}
	if rewritten, changed := bodyrules.Apply(updatedBody, req.Header.Get("Content-Type"), ep.GetType(), routeResult.Channel.BodyRules); changed {
		updatedBody = rewritten
	}
	if updatedBody != nil {
		modifiedBody = updatedBody
		req.Body = io.NopCloser(bytes.NewBuffer(modifiedBody))
		req.ContentLength = int64(len(modifiedBody))
		replayBody := append([]byte(nil), modifiedBody...)
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(replayBody)), nil }
	}

	return req, originalBody, nil
}

// 端点负责渠道鉴权，传输层负责连接、长度与压缩协商。
func skipProxyHeader(lower string) bool {
	switch lower {
	case "connection", "proxy-connection", "keep-alive", "te", "trailer",
		"transfer-encoding", "upgrade", "proxy-authorization", "proxy-authenticate",
		"authorization", "x-api-key", "x-goog-api-key", "api-key",
		"host", "content-length", "accept-encoding":
		return true
	}
	return false
}

func protectedDefaultHeader(lower string) bool {
	switch lower {
	case "cookie", "set-cookie", "x-auth-token", "content-type", "content-encoding",
		"expect", "anthropic-version", "forwarded", "x-real-ip", "cf-connecting-ip":
		return true
	}
	return skipProxyHeader(lower) || strings.HasPrefix(lower, "x-forwarded-") ||
		strings.HasSuffix(lower, "-api-key") || strings.HasSuffix(lower, "-token") ||
		strings.HasSuffix(lower, "-secret") || strings.HasSuffix(lower, "-password")
}

// 与模型测试一致，档案内的 User-Agent 优先于系统测试 UA。
func (rb *RequestBuilder) setHeaderProfiles(userAgent string, profiles []config.ModelTestClientHeaderProfile) {
	defaults := make(map[string]map[string]string, len(profiles)+1)
	defaults[""] = make(map[string]string)
	for _, profile := range profiles {
		if profile.ID == "" {
			continue
		}
		headers := make(map[string]string, len(profile.Headers)+1)
		for key, value := range profile.Headers {
			if value != "" && httpguts.ValidHeaderFieldName(key) && httpguts.ValidHeaderFieldValue(value) && !protectedDefaultHeader(strings.ToLower(key)) {
				headers[http.CanonicalHeaderKey(key)] = value
			}
		}
		defaults[profile.ID] = headers
	}
	if userAgent != "" && httpguts.ValidHeaderFieldValue(userAgent) {
		for _, headers := range defaults {
			if _, exists := headers["User-Agent"]; !exists {
				headers["User-Agent"] = userAgent
			}
		}
	}
	rb.profiles.Store(&defaults)
}

// copyHeaders 每次尝试只读取原始客户端头，避免重试时跨渠道继承默认值。
func (rb *RequestBuilder) copyHeaders(src, dst *http.Request, defaults map[string]string) {
	// Connection 声明的逐跳字段既不能透传，也不能通过默认配置补回。
	excluded := make(map[string]bool)
	for _, value := range src.Header.Values("Connection") {
		for _, item := range strings.Split(value, ",") {
			excluded[strings.ToLower(strings.TrimSpace(item))] = true
		}
	}
	for key, values := range src.Header {
		lower := strings.ToLower(key)
		if excluded[lower] || skipProxyHeader(lower) {
			continue
		}
		dst.Header[key] = append([]string(nil), values...)
		if len(defaults) > 0 {
			// 按字段是否存在判断，客户端显式传入空值也应保留。
			excluded[lower] = true
		}
	}
	for key, value := range defaults {
		lower := strings.ToLower(key)
		if !excluded[lower] && !protectedDefaultHeader(lower) {
			dst.Header.Set(key, value)
		}
	}
}

// IsStreamRequest 判断是否为流式请求
func (rb *RequestBuilder) IsStreamRequest(body []byte, endpointType string, requestPath string) bool {
	var reqData struct {
		Stream any `json:"stream"`
	}
	if err := json.Unmarshal(body, &reqData); err != nil {
		return false
	}
	stream, ok := reqData.Stream.(bool)
	return ok && stream
}
