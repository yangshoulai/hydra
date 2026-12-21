// Package convert 实现 Anthropic Messages 与 OpenAI Chat Completions 之间的协议转换。
//
// 转换只覆盖两种协议的公共语义：文本、图片、工具调用、推理内容、停止原因与用量。
// 无法对应的字段（如 Anthropic 的 cache_control、OpenAI 的 logprobs）会被丢弃。
package convert

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

// Converter 客户端协议与上游协议之间的转换器
type Converter interface {
	// ClientType / UpstreamType 转换两端的端点类型
	ClientType() string
	UpstreamType() string
	// ConvertRequest 把客户端请求体转换为上游请求体（模型名由上游端点随后改写）
	ConvertRequest(body []byte) ([]byte, error)
	// ConvertResponse 把上游非流式 2xx 响应体转换为客户端协议
	ConvertResponse(body []byte, clientModel string) ([]byte, error)
	// ConvertStream 把上游 SSE 流转换为客户端协议的 SSE 流
	ConvertStream(upstream io.ReadCloser, clientModel string, clientRequest []byte) io.ReadCloser
}

// Supported 返回支持的 (客户端协议 → 上游协议) 组合
func Supported() map[string][]string {
	return map[string][]string{
		endpoint.TypeAnthropicMessages:     {endpoint.TypeOpenAIChatCompletions},
		endpoint.TypeOpenAIChatCompletions: {endpoint.TypeAnthropicMessages},
	}
}

// IsSupported 判断转换组合是否可用
func IsSupported(clientType, upstreamType string) bool {
	for _, target := range Supported()[clientType] {
		if target == upstreamType {
			return true
		}
	}
	return false
}

// Get 获取转换器；同协议或不支持的组合返回 false
func Get(clientType, upstreamType string) (Converter, bool) {
	switch {
	case clientType == endpoint.TypeAnthropicMessages && upstreamType == endpoint.TypeOpenAIChatCompletions:
		return messagesViaChat{}, true
	case clientType == endpoint.TypeOpenAIChatCompletions && upstreamType == endpoint.TypeAnthropicMessages:
		return chatViaMessages{}, true
	default:
		return nil, false
	}
}

// ---- 小工具 ----

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

func asInt64(v any) int64 {
	n, _ := asNumber(v)
	return int64(n)
}

func copyIfPresent(dst, src map[string]any, dstKey, srcKey string) {
	if v, ok := src[srcKey]; ok && v != nil {
		dst[dstKey] = v
	}
}

func decode(body []byte) (map[string]any, error) {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// jsonText 把任意值编码为 JSON 字符串（工具参数用）
func jsonText(v any) string {
	if v == nil {
		return "{}"
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// parseJSONObject 把工具参数字符串解析为对象；失败时包装为 {"_raw": ...} 以免丢失
func parseJSONObject(s string) any {
	if s == "" {
		return map[string]any{}
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err == nil {
		if _, ok := v.(map[string]any); ok {
			return v
		}
	}
	return map[string]any{"_raw": s}
}

// SanitizeProtocolMap 校验并清理模型配置的协议转换声明：
// 仅保留端点列表中存在的客户端协议、且属于支持组合的映射；同协议映射被忽略。
func SanitizeProtocolMap(raw map[string]string, endpointTypes []string) (map[string]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	enabled := make(map[string]bool, len(endpointTypes))
	for _, typ := range endpointTypes {
		enabled[typ] = true
	}
	result := make(map[string]string, len(raw))
	for client, upstream := range raw {
		if upstream == "" || upstream == client {
			continue
		}
		if !enabled[client] {
			continue
		}
		if !IsSupported(client, upstream) {
			return nil, fmt.Errorf("不支持的协议转换：%s → %s", client, upstream)
		}
		result[client] = upstream
	}
	if len(result) == 0 {
		return nil, nil
	}
	return result, nil
}
