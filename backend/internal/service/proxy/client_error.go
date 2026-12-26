package proxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/service/convert"
)

// upstreamFailure 最近一次尝试的上游 HTTP 错误
type upstreamFailure struct {
	Status     int
	Detail     endpoint.UpstreamErrorDetail
	RetryAfter string
}

// writeFinalFailure 所有尝试失败后向客户端返回最终错误。
//
// 请求内容问题（400/413/422）透传上游说明，例如上下文超长，客户端才能据此处理；
// 限流返回 429；其余情况只说明网关侧失败，不暴露渠道与密钥细节。
func (ps *ProxyService) writeFinalFailure(c *gin.Context, proxyCtx *ProxyContext) {
	result := endpoint.ClientError{Status: http.StatusBadGateway, Message: ErrAllUpstreamAttemptsFailed.Error()}
	if failure := proxyCtx.UpstreamFailure; failure != nil {
		switch failure.Status {
		case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
			result = endpoint.ClientError{
				Status: failure.Status, Message: failure.Detail.Message, Type: failure.Detail.Type, Code: failure.Detail.Code,
			}
			if result.Message == "" {
				result.Message = fmt.Sprintf("upstream rejected the request (HTTP %d)", failure.Status)
			}
		case http.StatusTooManyRequests:
			result = endpoint.ClientError{Status: http.StatusTooManyRequests, Message: "all available upstream channels are rate limited, please retry later"}
			if failure.RetryAfter != "" && !c.Writer.Written() {
				c.Header("Retry-After", failure.RetryAfter)
			}
		default:
			result.Message = fmt.Sprintf("%s (last upstream status: %d)", ErrAllUpstreamAttemptsFailed.Error(), failure.Status)
		}
	}
	ps.writeClientError(c, proxyCtx, result)
}

// writeClientError 按响应当前状态写出错误：未提交时返回完整错误响应；
// 非流式保活已锁定状态码时写入错误 JSON；流式已输出内容时追加错误事件。
func (ps *ProxyService) writeClientError(c *gin.Context, proxyCtx *ProxyContext, e endpoint.ClientError) {
	e.TraceID = proxyCtx.TraceID
	switch {
	case proxyCtx.ResponseStatusLocked:
		payload, err := json.Marshal(e.Payload(endpoint.UsesAnthropicFormat(c.Request)))
		if err != nil {
			return
		}
		if err := ps.responseForwarder.writeBodyChunks(c, payload); err != nil {
			ps.logTraceDebug(proxyCtx.TraceID, "状态码锁定后写出错误响应失败", slog.String("error", err.Error()))
		}
		if proxyCtx.DebugMode {
			proxyCtx.ResponseBody = payload
		}
	case c.Writer.Written():
		ps.writeStreamError(c, proxyCtx, e.Message)
	default:
		endpoint.AbortWithClientError(c, e)
	}
}

// writeStreamError 在已提交的 SSE 响应末尾追加错误事件；非 SSE 流不追加内容，直接断开。
func (ps *ProxyService) writeStreamError(c *gin.Context, proxyCtx *ProxyContext, message string) {
	if !proxyCtx.StreamIsSSE || proxyCtx.Endpoint == nil {
		return
	}
	event := endpoint.ClientError{Status: http.StatusBadGateway, Message: message, TraceID: proxyCtx.TraceID}.SSEEvent(proxyCtx.Endpoint.GetType())
	if proxyCtx.StreamMidEvent {
		// 上一个事件只写了一半，先用空行结束它
		event = append([]byte("\n\n"), event...)
	}
	if _, err := c.Writer.Write(event); err != nil {
		return
	}
	c.Writer.Flush()
	if proxyCtx.DebugMode {
		proxyCtx.ResponseBody = append(proxyCtx.ResponseBody, event...)
	}
}

// publicErrorMessage 返回可以展示给 API 客户端的错误说明，网络错误中的上游地址不外露
func publicErrorMessage(err error) string {
	var upstreamErr *convert.UpstreamError
	switch {
	case errors.As(err, &upstreamErr):
		return upstreamErr.Message
	case errors.Is(err, ErrUpstreamStreamIdle):
		return "no data received within the idle timeout"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "connection closed before completion"
	default:
		return "connection error"
	}
}
