package convert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

// defaultAnthropicMaxTokens Anthropic 要求必填 max_tokens，客户端未指定时使用该值
const defaultAnthropicMaxTokens = 8192

// chatViaMessages 客户端使用 OpenAI Chat Completions，上游为 Anthropic Messages
type chatViaMessages struct{}

func (chatViaMessages) ClientType() string   { return endpoint.TypeOpenAIChatCompletions }
func (chatViaMessages) UpstreamType() string { return endpoint.TypeAnthropicMessages }

// ConvertRequest OpenAI Chat 请求 → Anthropic Messages 请求
func (chatViaMessages) ConvertRequest(body []byte) ([]byte, error) {
	src, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("解析 Chat 请求失败: %w", err)
	}
	dst := map[string]any{"model": src["model"]}
	maxTokens := asInt64(src["max_completion_tokens"])
	if maxTokens <= 0 {
		maxTokens = asInt64(src["max_tokens"])
	}
	if maxTokens <= 0 {
		maxTokens = defaultAnthropicMaxTokens
	}
	copyIfPresent(dst, src, "temperature", "temperature")
	copyIfPresent(dst, src, "top_p", "top_p")
	switch stop := src["stop"].(type) {
	case string:
		if stop != "" {
			dst["stop_sequences"] = []any{stop}
		}
	case []any:
		if len(stop) > 0 {
			dst["stop_sequences"] = stop
		}
	}
	if stream, _ := src["stream"].(bool); stream {
		dst["stream"] = true
	}
	if user := asString(src["user"]); user != "" {
		dst["metadata"] = map[string]any{"user_id": user}
	}
	if effort := asString(src["reasoning_effort"]); effort != "" && effort != "none" && effort != "minimal" {
		budget := int64(8192)
		switch effort {
		case "low":
			budget = 2048
		case "high":
			budget = 24576
		}
		dst["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
		if maxTokens <= budget {
			maxTokens = budget + 4096
		}
		// 开启 thinking 时 Anthropic 不允许自定义 temperature / top_p
		delete(dst, "temperature")
		delete(dst, "top_p")
	}
	dst["max_tokens"] = maxTokens

	systemParts := make([]string, 0)
	messages := make([]map[string]any, 0, len(asSlice(src["messages"])))
	appendMessage := func(role string, blocks []any) {
		if len(blocks) == 0 {
			return
		}
		// Anthropic 要求 user/assistant 交替，连续同角色消息合并
		if n := len(messages); n > 0 && messages[n-1]["role"] == role {
			messages[n-1]["content"] = append(messages[n-1]["content"].([]any), blocks...)
			return
		}
		messages = append(messages, map[string]any{"role": role, "content": blocks})
	}
	for _, raw := range asSlice(src["messages"]) {
		msg := asMap(raw)
		role := asString(msg["role"])
		switch role {
		case "system", "developer":
			if text := chatContentText(msg["content"]); text != "" {
				systemParts = append(systemParts, text)
			}
		case "tool":
			appendMessage("user", []any{map[string]any{
				"type": "tool_result", "tool_use_id": msg["tool_call_id"], "content": chatContentText(msg["content"]),
			}})
		case "assistant":
			blocks := chatContentBlocks(msg["content"])
			for _, rawCall := range asSlice(msg["tool_calls"]) {
				call := asMap(rawCall)
				fn := asMap(call["function"])
				blocks = append(blocks, map[string]any{
					"type": "tool_use", "id": firstNonEmpty(asString(call["id"]), newID("toolu_")),
					"name": fn["name"], "input": parseJSONObject(asString(fn["arguments"])),
				})
			}
			appendMessage("assistant", blocks)
		default:
			appendMessage("user", chatContentBlocks(msg["content"]))
		}
	}
	if len(systemParts) > 0 {
		dst["system"] = strings.Join(systemParts, "\n\n")
	}
	dst["messages"] = messages

	if tools := asSlice(src["tools"]); len(tools) > 0 {
		converted := make([]any, 0, len(tools))
		for _, raw := range tools {
			tool := asMap(raw)
			fn := asMap(tool["function"])
			if fn == nil {
				continue
			}
			schema := fn["parameters"]
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			item := map[string]any{"name": fn["name"], "input_schema": schema}
			copyIfPresent(item, fn, "description", "description")
			converted = append(converted, item)
		}
		if len(converted) > 0 {
			dst["tools"] = converted
		}
	}
	switch choice := src["tool_choice"].(type) {
	case string:
		switch choice {
		case "auto":
			dst["tool_choice"] = map[string]any{"type": "auto"}
		case "required":
			dst["tool_choice"] = map[string]any{"type": "any"}
		case "none":
			dst["tool_choice"] = map[string]any{"type": "none"}
		}
	case map[string]any:
		if name := asString(asMap(choice["function"])["name"]); name != "" {
			dst["tool_choice"] = map[string]any{"type": "tool", "name": name}
		}
	}
	if parallel, ok := src["parallel_tool_calls"].(bool); ok && !parallel && dst["tools"] != nil {
		tc := asMap(dst["tool_choice"])
		if tc == nil {
			tc = map[string]any{"type": "auto"}
		}
		tc["disable_parallel_tool_use"] = true
		dst["tool_choice"] = tc
	}
	return json.Marshal(dst)
}

func chatContentText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	parts := make([]string, 0)
	for _, raw := range asSlice(v) {
		part := asMap(raw)
		if t := asString(part["type"]); t == "text" || t == "input_text" {
			parts = append(parts, asString(part["text"]))
		}
	}
	return strings.Join(parts, "\n")
}

func chatContentBlocks(v any) []any {
	if s, ok := v.(string); ok {
		if s == "" {
			return []any{}
		}
		return []any{map[string]any{"type": "text", "text": s}}
	}
	blocks := make([]any, 0)
	for _, raw := range asSlice(v) {
		part := asMap(raw)
		switch asString(part["type"]) {
		case "text", "input_text":
			if text := asString(part["text"]); text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": text})
			}
		case "image_url":
			url := asString(asMap(part["image_url"])["url"])
			if url == "" {
				url = asString(part["image_url"])
			}
			if source := imageSourceFromURL(url); source != nil {
				blocks = append(blocks, map[string]any{"type": "image", "source": source})
			}
		}
	}
	return blocks
}

func imageSourceFromURL(url string) map[string]any {
	if url == "" {
		return nil
	}
	if strings.HasPrefix(url, "data:") {
		header, data, ok := strings.Cut(strings.TrimPrefix(url, "data:"), ",")
		if !ok {
			return nil
		}
		mediaType := strings.TrimSuffix(header, ";base64")
		return map[string]any{"type": "base64", "media_type": mediaType, "data": data}
	}
	return map[string]any{"type": "url", "url": url}
}

// ConvertResponse Anthropic Messages 响应 → OpenAI Chat 响应
func (chatViaMessages) ConvertResponse(body []byte, clientModel string) ([]byte, error) {
	src, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("解析 Messages 响应失败: %w", err)
	}
	text := strings.Builder{}
	reasoning := strings.Builder{}
	toolCalls := make([]any, 0)
	for _, raw := range asSlice(src["content"]) {
		block := asMap(raw)
		switch asString(block["type"]) {
		case "text":
			text.WriteString(asString(block["text"]))
		case "thinking":
			reasoning.WriteString(asString(block["thinking"]))
		case "tool_use":
			toolCalls = append(toolCalls, map[string]any{
				"id": block["id"], "type": "function",
				"function": map[string]any{"name": block["name"], "arguments": jsonText(block["input"])},
			})
		}
	}
	message := map[string]any{"role": "assistant", "content": text.String()}
	if reasoning.Len() > 0 {
		message["reasoning_content"] = reasoning.String()
	}
	if len(toolCalls) > 0 {
		message["tool_calls"] = toolCalls
		if text.Len() == 0 {
			message["content"] = nil
		}
	}
	out := map[string]any{
		"id":      "chatcmpl-" + strings.TrimPrefix(firstNonEmpty(asString(src["id"]), newID("")), "msg_"),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   firstNonEmpty(clientModel, asString(src["model"])),
		"choices": []any{map[string]any{
			"index": 0, "message": message, "finish_reason": anthropicStopToChat(asString(src["stop_reason"])),
		}},
		"usage": anthropicUsageToChat(asMap(src["usage"])),
	}
	return json.Marshal(out)
}

func anthropicStopToChat(reason string) string {
	switch reason {
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	case "refusal":
		return "content_filter"
	default:
		return "stop"
	}
}

// anthropicUsageToChat OpenAI 的 prompt_tokens 包含缓存读写
func anthropicUsageToChat(usage map[string]any) map[string]any {
	input := asInt64(usage["input_tokens"])
	cacheRead := asInt64(usage["cache_read_input_tokens"])
	cacheWrite := asInt64(usage["cache_creation_input_tokens"])
	output := asInt64(usage["output_tokens"])
	prompt := input + cacheRead + cacheWrite
	out := map[string]any{"prompt_tokens": prompt, "completion_tokens": output, "total_tokens": prompt + output}
	if cacheRead > 0 {
		out["prompt_tokens_details"] = map[string]any{"cached_tokens": cacheRead}
	}
	return out
}

// ConvertStream Anthropic Messages SSE → OpenAI Chat SSE
func (chatViaMessages) ConvertStream(upstream io.ReadCloser, clientModel string, clientRequest []byte) io.ReadCloser {
	state := &messagesToChatStream{model: clientModel, created: time.Now().Unix(), toolIndex: map[int]int{}}
	if req, err := decode(clientRequest); err == nil {
		if opts := asMap(req["stream_options"]); opts != nil {
			state.includeUsage, _ = opts["include_usage"].(bool)
		}
	}
	return newLineTransformer(upstream, state.handleLine, state.finish)
}

type messagesToChatStream struct {
	model        string
	id           string
	created      int64
	includeUsage bool
	roleSent     bool
	done         bool
	toolIndex    map[int]int // Anthropic content block index → OpenAI tool_calls index
	nextTool     int
	usage        map[string]any
	finishReason string
}

func (s *messagesToChatStream) chunk(delta map[string]any, finish any) map[string]any {
	return map[string]any{
		"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.model,
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
	}
}

func (s *messagesToChatStream) emit(out *bytes.Buffer, delta map[string]any) {
	if !s.roleSent {
		delta["role"] = "assistant"
		s.roleSent = true
	}
	writeSSE(out, "", s.chunk(delta, nil))
}

func (s *messagesToChatStream) handleLine(line []byte, out *bytes.Buffer) {
	line = bytes.TrimSpace(line)
	if !bytes.HasPrefix(line, []byte("data:")) {
		return
	}
	event, err := decode(bytes.TrimSpace(line[5:]))
	if err != nil {
		return
	}
	switch asString(event["type"]) {
	case "message_start":
		msg := asMap(event["message"])
		s.id = "chatcmpl-" + strings.TrimPrefix(firstNonEmpty(asString(msg["id"]), newID("")), "msg_")
		if s.model == "" {
			s.model = asString(msg["model"])
		}
		s.usage = asMap(msg["usage"])
		s.emit(out, map[string]any{"content": ""})
	case "content_block_start":
		block := asMap(event["content_block"])
		if asString(block["type"]) == "tool_use" {
			idx := s.nextTool
			s.nextTool++
			s.toolIndex[int(asInt64(event["index"]))] = idx
			s.emit(out, map[string]any{"tool_calls": []any{map[string]any{
				"index": idx, "id": block["id"], "type": "function",
				"function": map[string]any{"name": block["name"], "arguments": ""},
			}}})
		}
	case "content_block_delta":
		delta := asMap(event["delta"])
		switch asString(delta["type"]) {
		case "text_delta":
			s.emit(out, map[string]any{"content": asString(delta["text"])})
		case "thinking_delta":
			s.emit(out, map[string]any{"reasoning_content": asString(delta["thinking"])})
		case "input_json_delta":
			idx, ok := s.toolIndex[int(asInt64(event["index"]))]
			if ok {
				s.emit(out, map[string]any{"tool_calls": []any{map[string]any{
					"index": idx, "function": map[string]any{"arguments": asString(delta["partial_json"])},
				}}})
			}
		}
	case "message_delta":
		if usage := asMap(event["usage"]); usage != nil {
			if s.usage == nil {
				s.usage = map[string]any{}
			}
			for k, v := range usage {
				s.usage[k] = v
			}
		}
		if reason := asString(asMap(event["delta"])["stop_reason"]); reason != "" {
			s.finishReason = anthropicStopToChat(reason)
		}
	case "message_stop":
		s.finish(out)
	case "error":
		errObj := asMap(event["error"])
		writeSSE(out, "", map[string]any{"error": map[string]any{
			"message": asString(errObj["message"]), "type": firstNonEmpty(asString(errObj["type"]), "upstream_error"),
		}})
	}
}

func (s *messagesToChatStream) finish(out *bytes.Buffer) {
	if s.done || s.id == "" {
		return
	}
	s.done = true
	finish := s.finishReason
	if finish == "" {
		finish = "stop"
	}
	writeSSE(out, "", s.chunk(map[string]any{}, finish))
	if s.includeUsage {
		writeSSE(out, "", map[string]any{
			"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.model,
			"choices": []any{}, "usage": anthropicUsageToChat(s.usage),
		})
	}
	out.WriteString("data: [DONE]\n\n")
}
