package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/endpoint"
	"golang.org/x/net/http/httpguts"
)

// RequestBuilder 代理请求构建器
type RequestBuilder struct{}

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

	// 构建上游 URL
	requestPath := strings.TrimLeft(c.Request.URL.Path, "/")
	upstreamURL := strings.TrimRight(routeResult.Channel.BaseURL, "/") + "/" + requestPath
	if c.Request.URL.RawQuery != "" {
		upstreamURL += "?" + c.Request.URL.RawQuery
	}

	// 创建新请求（绑定客户端上下文，客户端断开时可自动取消上游请求）
	req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, upstreamURL, bytes.NewBuffer(modifiedBody))
	if err != nil {
		return nil, originalBody, err
	}

	// 复制必要的 Headers
	rb.copyHeaders(c.Request, req, routeResult.Channel.ProxyDefaultHeaders)

	// 使用端点的配置方法设置请求头和请求体
	updatedBody, err := ep.ConfigureRequest(req, routeResult.Key.ChannelKeyValue, routeResult.ChannelModel, modifiedBody)
	if err != nil {
		return nil, originalBody, err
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

// NormalizeDefaultHeaders 在保存渠道时统一校验，避免大小写不同的同名配置随机覆盖。
func NormalizeDefaultHeaders(headers map[string]string) (map[string]string, error) {
	if len(headers) == 0 {
		return nil, nil
	}
	if len(headers) > 30 {
		return nil, fmt.Errorf("每个渠道最多配置 30 个默认请求头")
	}
	result := make(map[string]string, len(headers))
	for name, value := range headers {
		if !httpguts.ValidHeaderFieldName(name) || len(name) > 128 {
			return nil, fmt.Errorf("默认请求头名称无效或超过 128 个字符")
		}
		if protectedDefaultHeader(strings.ToLower(name)) {
			return nil, fmt.Errorf("不允许配置受保护的请求头 %s", name)
		}
		name = http.CanonicalHeaderKey(name)
		if _, exists := result[name]; exists {
			return nil, fmt.Errorf("默认请求头 %s 重复", name)
		}
		if !httpguts.ValidHeaderFieldValue(value) || strings.TrimSpace(value) == "" || len(value) > 2000 {
			return nil, fmt.Errorf("请求头 %s 的值为空、包含非法字符或超过 2000 字节", name)
		}
		result[name] = strings.TrimSpace(value)
	}
	return result, nil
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
	var reqData map[string]any
	if err := json.Unmarshal(body, &reqData); err != nil {
		return false
	}

	stream, ok := reqData["stream"].(bool)
	return ok && stream
}
