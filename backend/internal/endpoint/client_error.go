package endpoint

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// ClientError 返回给 API 客户端的错误；Type / Code 为空时按状态码补全
type ClientError struct {
	Status  int
	Message string
	Type    string
	Code    string
	TraceID string
}

// UsesAnthropicFormat 判断请求方是否使用 Anthropic 协议（路径或版本头）
func UsesAnthropicFormat(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.URL != nil && strings.HasPrefix(r.URL.Path, "/v1/messages") {
		return true
	}
	return r.URL != nil && strings.HasPrefix(r.URL.Path, "/v1/models") && r.Header.Get("Anthropic-Version") != ""
}

func (e ClientError) normalized() ClientError {
	if e.Status == 0 {
		e.Status = http.StatusBadGateway
	}
	if e.Message == "" {
		e.Message = http.StatusText(e.Status)
	}
	if e.Type == "" {
		switch e.Status {
		case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusConflict:
			e.Type = "invalid_request_error"
		case http.StatusUnauthorized:
			e.Type = "authentication_error"
		case http.StatusForbidden:
			e.Type = "permission_error"
		case http.StatusNotFound:
			e.Type = "not_found_error"
		case http.StatusRequestEntityTooLarge:
			e.Type = "request_too_large"
		case http.StatusTooManyRequests:
			e.Type = "rate_limit_error"
		default:
			e.Type = "api_error"
		}
	}
	if e.Code == "" {
		e.Code = e.Type
	}
	return e
}

// Payload 按客户端协议构造错误响应体
func (e ClientError) Payload(anthropic bool) map[string]any {
	e = e.normalized()
	if anthropic {
		errType := e.Type
		if e.Code == "insufficient_quota" {
			errType = "billing_error"
		}
		return map[string]any{
			"type":       "error",
			"error":      map[string]any{"type": errType, "message": e.Message},
			"request_id": e.TraceID,
		}
	}
	return map[string]any{"error": map[string]any{
		"message": e.Message, "type": e.Type, "param": nil, "code": e.Code, "trace_id": e.TraceID,
	}}
}

// AbortWithClientError 以客户端所用协议的格式返回错误并终止后续处理
func AbortWithClientError(c *gin.Context, e ClientError) {
	e = e.normalized()
	c.AbortWithStatusJSON(e.Status, e.Payload(UsesAnthropicFormat(c.Request)))
}

// SSEEvent 构造流式响应中途失败时的错误事件。客户端据此识别失败，而不是把截断的内容当成完整结果。
func (e ClientError) SSEEvent(endpointType string) []byte {
	e = e.normalized()
	event := ""
	var payload any
	switch endpointType {
	case TypeAnthropicMessages:
		event, payload = "error", e.Payload(true)
	case TypeOpenAIResponses:
		event = "error"
		payload = map[string]any{"type": "error", "code": e.Code, "message": e.Message, "param": nil}
	default:
		payload = e.Payload(false)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	if event == "" {
		return []byte("data: " + string(data) + "\n\n")
	}
	return []byte("event: " + event + "\ndata: " + string(data) + "\n\n")
}

// UpstreamErrorDetail 从上游错误响应体中提取的可读信息
type UpstreamErrorDetail struct {
	Message string
	Type    string
	Code    string
}

// ParseUpstreamError 解析常见的错误结构：{"error":{...}}、{"error":"..."}、{"message":"..."}、{"detail":"..."}
func ParseUpstreamError(body []byte) (UpstreamErrorDetail, bool) {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return UpstreamErrorDetail{}, false
	}
	text := func(v any) string { s, _ := v.(string); return s }
	switch e := payload["error"].(type) {
	case map[string]any:
		detail := UpstreamErrorDetail{Message: text(e["message"]), Type: text(e["type"]), Code: text(e["code"])}
		if detail.Message == "" {
			raw, _ := json.Marshal(e)
			detail.Message = string(raw)
		}
		return detail, true
	case string:
		if e != "" {
			return UpstreamErrorDetail{Message: e}, true
		}
	}
	for _, key := range []string{"message", "detail", "msg", "error_msg"} {
		if message := text(payload[key]); message != "" {
			return UpstreamErrorDetail{Message: message, Type: text(payload["type"]), Code: text(payload["code"])}, true
		}
	}
	return UpstreamErrorDetail{}, false
}

// ErrorInSuccessBody 识别「HTTP 200 但响应体是错误」的上游（中转站常见）。
// 只有存在 error 且没有任何正常结果字段时才判定为错误。
func ErrorInSuccessBody(body []byte) (UpstreamErrorDetail, bool) {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(body, &probe); err != nil {
		return UpstreamErrorDetail{}, false
	}
	raw, ok := probe["error"]
	if !ok || string(raw) == "null" || string(raw) == `""` || string(raw) == "{}" || string(raw) == "false" {
		return UpstreamErrorDetail{}, false
	}
	for _, key := range []string{"choices", "content", "output", "data", "results", "text", "response"} {
		if value, exists := probe[key]; exists && string(value) != "null" && string(value) != "[]" {
			return UpstreamErrorDetail{}, false
		}
	}
	return ParseUpstreamError(body)
}
