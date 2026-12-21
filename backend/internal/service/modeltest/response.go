package modeltest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

// 响应解析：从各协议的非流式 / 流式响应中提取可预览的文本或图片，并校验流式响应。

const (
	maxModelTestPreviewTextRunes  = 4000
	maxModelTestPreviewRawRunes   = 4000
	maxModelTestPreviewImageBytes = 6 * 1024 * 1024
)

func buildResponseContent(endpointType string, stream bool, body []byte) *ResponseContent {
	if len(body) == 0 {
		return nil
	}
	if endpointType == endpoint.TypeOpenAIAudioSpeech && !strings.HasPrefix(strings.TrimSpace(string(body[:min(len(body), 16)])), "{") {
		return &ResponseContent{Type: "text", Text: fmt.Sprintf("已收到音频数据 %d 字节", len(body))}
	}
	raw := truncatePreviewText(strings.TrimSpace(string(body)), maxModelTestPreviewRawRunes)

	if stream {
		if text := extractStreamResponseText(endpointType, body); text != "" {
			return &ResponseContent{Type: "text", Text: truncatePreviewText(text, maxModelTestPreviewTextRunes), Raw: raw}
		}
		return &ResponseContent{Type: "raw", Raw: raw}
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return &ResponseContent{Type: "raw", Raw: raw}
	}

	switch endpointType {
	case endpoint.TypeOpenAIImagesGenerations, endpoint.TypeOpenAIImagesEdits:
		if content := extractImageResponseContent(payload); content != nil {
			content.Raw = raw
			return content
		}
	case endpoint.TypeOpenAIChatCompletions:
		if text := extractOpenAIChatResponseText(payload); text != "" {
			return &ResponseContent{Type: "text", Text: truncatePreviewText(text, maxModelTestPreviewTextRunes), Raw: raw}
		}
	case endpoint.TypeOpenAIResponses:
		if text := extractOpenAIResponsesText(payload); text != "" {
			return &ResponseContent{Type: "text", Text: truncatePreviewText(text, maxModelTestPreviewTextRunes), Raw: raw}
		}
	case endpoint.TypeAnthropicMessages:
		if text := extractAnthropicMessagesText(payload); text != "" {
			return &ResponseContent{Type: "text", Text: truncatePreviewText(text, maxModelTestPreviewTextRunes), Raw: raw}
		}
	}

	return &ResponseContent{Type: "json", Raw: raw}
}

func extractImageResponseContent(payload map[string]any) *ResponseContent {
	data := asAnySlice(payload["data"])
	if len(data) == 0 {
		return nil
	}
	item := asStringAnyMap(data[0])
	if item == nil {
		return nil
	}

	text := strings.TrimSpace(asString(item["revised_prompt"]))
	if text == "" {
		text = strings.TrimSpace(asString(payload["revised_prompt"]))
	}

	if imageURL := strings.TrimSpace(asString(item["url"])); imageURL != "" {
		return &ResponseContent{Type: "image", Text: truncatePreviewText(text, maxModelTestPreviewTextRunes), ImageURL: imageURL}
	}

	b64 := strings.TrimSpace(asString(item["b64_json"]))
	if b64 == "" {
		return nil
	}
	if strings.HasPrefix(b64, "data:image/") {
		return &ResponseContent{Type: "image", Text: truncatePreviewText(text, maxModelTestPreviewTextRunes), ImageURL: b64}
	}
	if len(b64) > maxModelTestPreviewImageBytes {
		sizeMB := float64(len(b64)) / 1024 / 1024
		message := fmt.Sprintf("上游返回了 base64 图片（约 %.1f MB），超过预览限制，已省略图片预览", sizeMB)
		if text != "" {
			message = text + "\n" + message
		}
		return &ResponseContent{Type: "text", Text: truncatePreviewText(message, maxModelTestPreviewTextRunes)}
	}
	return &ResponseContent{Type: "image", Text: truncatePreviewText(text, maxModelTestPreviewTextRunes), ImageURL: "data:image/png;base64," + b64}
}

func extractOpenAIChatResponseText(payload map[string]any) string {
	var parts []string
	for _, item := range asAnySlice(payload["choices"]) {
		choice := asStringAnyMap(item)
		if choice == nil {
			continue
		}
		if message := asStringAnyMap(choice["message"]); message != nil {
			parts = appendNonEmpty(parts, extractTextValue(message["content"]))
		}
		if delta := asStringAnyMap(choice["delta"]); delta != nil {
			parts = appendNonEmpty(parts, extractTextValue(delta["content"]))
		}
		parts = appendNonEmpty(parts, extractTextValue(choice["text"]))
	}
	return joinPreviewParts(parts)
}

func extractOpenAIResponsesText(payload map[string]any) string {
	if text := strings.TrimSpace(asString(payload["output_text"])); text != "" {
		return text
	}

	var parts []string
	for _, item := range asAnySlice(payload["output"]) {
		output := asStringAnyMap(item)
		if output == nil {
			continue
		}
		parts = appendNonEmpty(parts, extractTextValue(output["content"]))
		parts = appendNonEmpty(parts, extractTextValue(output["text"]))
	}
	return joinPreviewParts(parts)
}

func extractAnthropicMessagesText(payload map[string]any) string {
	return extractTextValue(payload["content"])
}

func extractStreamResponseText(endpointType string, body []byte) string {
	lines := strings.Split(string(body), "\n")
	var incrementalParts []string
	var fallbackParts []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(data), &payload); err != nil {
			continue
		}
		switch endpointType {
		case endpoint.TypeOpenAIChatCompletions:
			incrementalParts = appendStreamPart(incrementalParts, extractOpenAIChatStreamText(payload))
			fallbackParts = appendNonEmpty(fallbackParts, extractOpenAIChatResponseText(payload))
		case endpoint.TypeOpenAIResponses:
			incrementalParts = appendStreamPart(incrementalParts, extractOpenAIResponsesStreamText(payload))
			fallbackParts = appendNonEmpty(fallbackParts, extractOpenAIResponsesText(payload))
			fallbackParts = appendNonEmpty(fallbackParts, asString(payload["text"]))
		case endpoint.TypeAnthropicMessages:
			incrementalParts = appendStreamPart(incrementalParts, extractAnthropicStreamText(payload))
			fallbackParts = appendNonEmpty(fallbackParts, extractAnthropicMessagesText(payload))
		default:
			incrementalParts = appendStreamPart(incrementalParts, extractTextValuePreserveSpace(payload))
			fallbackParts = appendNonEmpty(fallbackParts, extractTextValue(payload))
		}
	}
	if text := joinStreamParts(incrementalParts); text != "" {
		return text
	}
	return joinPreviewParts(fallbackParts)
}

func extractOpenAIChatStreamText(payload map[string]any) string {
	var parts []string
	for _, item := range asAnySlice(payload["choices"]) {
		choice := asStringAnyMap(item)
		if choice == nil {
			continue
		}
		if delta := asStringAnyMap(choice["delta"]); delta != nil {
			parts = appendStreamPart(parts, extractTextValuePreserveSpace(delta["content"]))
		}
		parts = appendStreamPart(parts, extractTextValuePreserveSpace(choice["text"]))
	}
	return concatStreamParts(parts)
}

func extractOpenAIResponsesStreamText(payload map[string]any) string {
	var parts []string
	parts = appendStreamPart(parts, asString(payload["delta"]))
	return concatStreamParts(parts)
}

func extractAnthropicStreamText(payload map[string]any) string {
	var parts []string
	if delta := asStringAnyMap(payload["delta"]); delta != nil {
		parts = appendStreamPart(parts, extractTextValuePreserveSpace(delta["text"]))
	}
	if block := asStringAnyMap(payload["content_block"]); block != nil {
		parts = appendStreamPart(parts, extractTextValuePreserveSpace(block["text"]))
	}
	return concatStreamParts(parts)
}

func extractTextValue(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		var parts []string
		for _, item := range v {
			parts = appendNonEmpty(parts, extractTextValue(item))
		}
		return joinPreviewParts(parts)
	case map[string]any:
		for _, key := range []string{"text", "content", "delta"} {
			if text := extractTextValue(v[key]); text != "" {
				return text
			}
		}
		return ""
	default:
		return ""
	}
}

func extractTextValuePreserveSpace(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			parts = appendStreamPart(parts, extractTextValuePreserveSpace(item))
		}
		return concatStreamParts(parts)
	case map[string]any:
		for _, key := range []string{"text", "content", "delta"} {
			if text := extractTextValuePreserveSpace(v[key]); text != "" {
				return text
			}
		}
		return ""
	default:
		return ""
	}
}

func asAnySlice(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	return nil
}

func asStringAnyMap(value any) map[string]any {
	if item, ok := value.(map[string]any); ok {
		return item
	}
	return nil
}

func asString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func appendNonEmpty(parts []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return parts
	}
	return append(parts, value)
}

func appendStreamPart(parts []string, value string) []string {
	if value == "" {
		return parts
	}
	return append(parts, value)
}

func joinPreviewParts(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func concatStreamParts(parts []string) string {
	return strings.Join(parts, "")
}

func joinStreamParts(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return strings.TrimSpace(strings.Join(parts, ""))
}

func truncatePreviewText(text string, maxRunes int) string {
	text = strings.TrimSpace(text)
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "…"
}

func validateStreamTestResponse(statusCode int, body []byte) (bool, string) {
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return false, "non-success status code"
	}

	content := strings.TrimSpace(string(body))
	if content == "" {
		return false, "empty stream response"
	}

	lines := strings.Split(content, "\n")
	hasDataFrame := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		hasDataFrame = true
		if strings.HasPrefix(data, "{") {
			var payload map[string]any
			if err := json.Unmarshal([]byte(data), &payload); err == nil {
				if errObj, ok := payload["error"]; ok {
					return false, fmt.Sprintf("stream error: %v", errObj)
				}
			}
		}
	}

	if !hasDataFrame {
		return false, "no stream data frame"
	}

	return true, ""
}

func buildCombinedTestMessage(nonStreamSuccess bool, nonStreamMessage string, streamResult ModeResult) string {
	if nonStreamSuccess {
		return "非流式测试成功"
	}

	if streamResult.Tested {
		if streamResult.Success {
			return fmt.Sprintf("非流式失败，流式回退成功（非流式: %s；流式: %s）", nonStreamMessage, streamResult.Message)
		}
		return fmt.Sprintf("非流式: %s；流式: %s", nonStreamMessage, streamResult.Message)
	}

	return nonStreamMessage
}
