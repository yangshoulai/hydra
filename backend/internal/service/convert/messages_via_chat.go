package convert

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

// messagesViaChat 客户端使用 Anthropic Messages，上游为 OpenAI Chat Completions
type messagesViaChat struct{}

func (messagesViaChat) ClientType() string   { return endpoint.TypeAnthropicMessages }
func (messagesViaChat) UpstreamType() string { return endpoint.TypeOpenAIChatCompletions }

// ConvertRequest Anthropic Messages 请求 → OpenAI Chat 请求
func (messagesViaChat) ConvertRequest(body []byte) ([]byte, error) {
	src, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("解析 Messages 请求失败: %w", err)
	}
	dst := map[string]any{"model": src["model"]}
	copyIfPresent(dst, src, "max_tokens", "max_tokens")
	copyIfPresent(dst, src, "temperature", "temperature")
	copyIfPresent(dst, src, "top_p", "top_p")
	copyIfPresent(dst, src, "stop", "stop_sequences")
	if stream, _ := src["stream"].(bool); stream {
		dst["stream"] = true
		dst["stream_options"] = map[string]any{"include_usage": true}
	}
	if meta := asMap(src["metadata"]); meta != nil {
		if user := asString(meta["user_id"]); user != "" {
			dst["user"] = user
		}
	}
	if thinking := asMap(src["thinking"]); asString(thinking["type"]) == "enabled" {
		budget := asInt64(thinking["budget_tokens"])
		switch {
		case budget >= 16000:
			dst["reasoning_effort"] = "high"
		case budget >= 4000:
			dst["reasoning_effort"] = "medium"
		default:
			dst["reasoning_effort"] = "low"
		}
	}

	messages := make([]any, 0, len(asSlice(src["messages"]))+1)
	if system := anthropicSystemText(src["system"]); system != "" {
		messages = append(messages, map[string]any{"role": "system", "content": system})
	}
	for _, raw := range asSlice(src["messages"]) {
		messages = append(messages, anthropicMessageToChat(asMap(raw))...)
	}
	dst["messages"] = messages

	if tools := asSlice(src["tools"]); len(tools) > 0 {
		converted := make([]any, 0, len(tools))
		for _, raw := range tools {
			tool := asMap(raw)
			name := asString(tool["name"])
			if name == "" {
				continue // 服务端工具（web_search 等）无法转换
			}
			fn := map[string]any{"name": name, "parameters": tool["input_schema"]}
			copyIfPresent(fn, tool, "description", "description")
			if fn["parameters"] == nil {
				fn["parameters"] = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			converted = append(converted, map[string]any{"type": "function", "function": fn})
		}
		if len(converted) > 0 {
			dst["tools"] = converted
		}
	}
	if choice := asMap(src["tool_choice"]); choice != nil {
		switch asString(choice["type"]) {
		case "auto":
			dst["tool_choice"] = "auto"
		case "any":
			dst["tool_choice"] = "required"
		case "none":
			dst["tool_choice"] = "none"
		case "tool":
			dst["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": choice["name"]}}
		}
		if disable, _ := choice["disable_parallel_tool_use"].(bool); disable && dst["tools"] != nil {
			dst["parallel_tool_calls"] = false
		}
	}
	return json.Marshal(dst)
}

func anthropicSystemText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	parts := make([]string, 0)
	for _, raw := range asSlice(v) {
		block := asMap(raw)
		if asString(block["type"]) == "text" {
			parts = append(parts, asString(block["text"]))
		}
	}
	return strings.Join(parts, "\n\n")
}

// anthropicMessageToChat 一条 Anthropic 消息可能拆成多条 Chat 消息（tool_result 独立为 role=tool）。
func anthropicMessageToChat(msg map[string]any) []any {
	role := asString(msg["role"])
	if content, ok := msg["content"].(string); ok {
		return []any{map[string]any{"role": role, "content": content}}
	}
	result := make([]any, 0, 1)
	parts := make([]any, 0)
	toolCalls := make([]any, 0)
	for _, raw := range asSlice(msg["content"]) {
		block := asMap(raw)
		switch asString(block["type"]) {
		case "text":
			parts = append(parts, map[string]any{"type": "text", "text": block["text"]})
		case "image":
			if url := anthropicImageURL(asMap(block["source"])); url != "" {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
			}
		case "tool_use":
			toolCalls = append(toolCalls, map[string]any{
				"id":       block["id"],
				"type":     "function",
				"function": map[string]any{"name": block["name"], "arguments": jsonText(block["input"])},
			})
		case "tool_result":
			result = append(result, map[string]any{
				"role":         "tool",
				"tool_call_id": block["tool_use_id"],
				"content":      toolResultText(block),
			})
		}
	}
	if role == "assistant" {
		msgOut := map[string]any{"role": "assistant"}
		text := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := asString(asMap(p)["text"]); s != "" {
				text = append(text, s)
			}
		}
		msgOut["content"] = strings.Join(text, "")
		if len(toolCalls) > 0 {
			msgOut["tool_calls"] = toolCalls
			if msgOut["content"] == "" {
				msgOut["content"] = nil
			}
		}
		return append(result, msgOut)
	}
	if len(parts) > 0 {
		// tool 消息必须紧跟 assistant 的 tool_calls，用户的追加内容放在其后
		result = append(result, map[string]any{"role": role, "content": parts})
	}
	return result
}

func anthropicImageURL(source map[string]any) string {
	switch asString(source["type"]) {
	case "base64":
		return "data:" + asString(source["media_type"]) + ";base64," + asString(source["data"])
	case "url":
		return asString(source["url"])
	}
	return ""
}

func toolResultText(block map[string]any) string {
	text := ""
	if s, ok := block["content"].(string); ok {
		text = s
	} else {
		parts := make([]string, 0)
		for _, raw := range asSlice(block["content"]) {
			item := asMap(raw)
			if asString(item["type"]) == "text" {
				parts = append(parts, asString(item["text"]))
			}
		}
		text = strings.Join(parts, "\n")
	}
	if isErr, _ := block["is_error"].(bool); isErr {
		return "[tool error] " + text
	}
	return text
}

// ConvertResponse OpenAI Chat 响应 → Anthropic Messages 响应
func (messagesViaChat) ConvertResponse(body []byte, clientModel string) ([]byte, error) {
	src, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("解析 Chat 响应失败: %w", err)
	}
	choice := asMap(firstOf(asSlice(src["choices"])))
	message := asMap(choice["message"])
	content := make([]any, 0, 2)
	if reasoning := firstNonEmpty(asString(message["reasoning_content"]), asString(message["reasoning"])); reasoning != "" {
		content = append(content, map[string]any{"type": "thinking", "thinking": reasoning, "signature": ""})
	}
	if text := asString(message["content"]); text != "" {
		content = append(content, map[string]any{"type": "text", "text": text})
	}
	for _, raw := range asSlice(message["tool_calls"]) {
		call := asMap(raw)
		fn := asMap(call["function"])
		content = append(content, map[string]any{
			"type": "tool_use", "id": firstNonEmpty(asString(call["id"]), newID("toolu_")),
			"name": fn["name"], "input": parseJSONObject(asString(fn["arguments"])),
		})
	}
	out := map[string]any{
		"id":            "msg_" + strings.TrimPrefix(firstNonEmpty(asString(src["id"]), newID("")), "chatcmpl-"),
		"type":          "message",
		"role":          "assistant",
		"model":         firstNonEmpty(clientModel, asString(src["model"])),
		"content":       content,
		"stop_reason":   chatFinishToAnthropic(asString(choice["finish_reason"])),
		"stop_sequence": nil,
		"usage":         chatUsageToAnthropic(asMap(src["usage"])),
	}
	return json.Marshal(out)
}

func chatFinishToAnthropic(reason string) string {
	switch reason {
	case "length":
		return "max_tokens"
	case "tool_calls", "function_call":
		return "tool_use"
	case "content_filter":
		return "refusal"
	default:
		return "end_turn"
	}
}

// chatUsageToAnthropic Anthropic 的 input_tokens 不含缓存读，需从 prompt_tokens 中扣除
func chatUsageToAnthropic(usage map[string]any) map[string]any {
	prompt := asInt64(usage["prompt_tokens"])
	cached := asInt64(asMap(usage["prompt_tokens_details"])["cached_tokens"])
	if cached > prompt {
		cached = 0
	}
	out := map[string]any{"input_tokens": prompt - cached, "output_tokens": asInt64(usage["completion_tokens"])}
	if cached > 0 {
		out["cache_read_input_tokens"] = cached
	}
	return out
}

// ConvertStream OpenAI Chat SSE → Anthropic Messages SSE
func (messagesViaChat) ConvertStream(upstream io.ReadCloser, clientModel string, _ []byte) io.ReadCloser {
	state := &chatToMessagesStream{model: clientModel, toolBlocks: map[int]int{}}
	return newLineTransformer(upstream, state.handleLine, state.finish)
}

type chatToMessagesStream struct {
	model        string
	started      bool
	finished     bool
	blockIndex   int    // 当前打开块的索引
	nextBlock    int    // 下一个块的索引
	openBlock    string // "", "text", "thinking", "tool"
	toolBlocks   map[int]int
	openToolIdx  int
	stopReason   string
	inputTokens  int64
	cachedTokens int64
	outputTokens int64
}

func (s *chatToMessagesStream) handleLine(line []byte, out *bytes.Buffer) {
	line = bytes.TrimSpace(line)
	if !bytes.HasPrefix(line, []byte("data:")) {
		return
	}
	data := bytes.TrimSpace(line[5:])
	if bytes.Equal(data, []byte("[DONE]")) {
		s.finish(out)
		return
	}
	chunk, err := decode(data)
	if err != nil {
		return
	}
	if errObj := asMap(chunk["error"]); errObj != nil {
		writeSSE(out, "error", map[string]any{"type": "error", "error": map[string]any{"type": "api_error", "message": firstNonEmpty(asString(errObj["message"]), string(data))}})
		return
	}
	s.ensureStarted(out, chunk)
	if usage := asMap(chunk["usage"]); usage != nil {
		s.inputTokens = asInt64(usage["prompt_tokens"])
		s.cachedTokens = asInt64(asMap(usage["prompt_tokens_details"])["cached_tokens"])
		s.outputTokens = asInt64(usage["completion_tokens"])
	}
	for _, raw := range asSlice(chunk["choices"]) {
		choice := asMap(raw)
		delta := asMap(choice["delta"])
		if reasoning := firstNonEmpty(asString(delta["reasoning_content"]), asString(delta["reasoning"])); reasoning != "" {
			s.openKind(out, "thinking", map[string]any{"type": "thinking", "thinking": "", "signature": ""})
			writeSSE(out, "content_block_delta", map[string]any{"type": "content_block_delta", "index": s.blockIndex, "delta": map[string]any{"type": "thinking_delta", "thinking": reasoning}})
		}
		if text := asString(delta["content"]); text != "" {
			s.openKind(out, "text", map[string]any{"type": "text", "text": ""})
			writeSSE(out, "content_block_delta", map[string]any{"type": "content_block_delta", "index": s.blockIndex, "delta": map[string]any{"type": "text_delta", "text": text}})
		}
		for _, rawCall := range asSlice(delta["tool_calls"]) {
			call := asMap(rawCall)
			idx := int(asInt64(call["index"]))
			fn := asMap(call["function"])
			if _, ok := s.toolBlocks[idx]; !ok {
				s.closeBlock(out)
				s.blockIndex = s.nextBlock
				s.nextBlock++
				s.toolBlocks[idx] = s.blockIndex
				s.openBlock, s.openToolIdx = "tool", idx
				writeSSE(out, "content_block_start", map[string]any{"type": "content_block_start", "index": s.blockIndex, "content_block": map[string]any{
					"type": "tool_use", "id": firstNonEmpty(asString(call["id"]), newID("toolu_")), "name": asString(fn["name"]), "input": map[string]any{},
				}})
			}
			if args := asString(fn["arguments"]); args != "" {
				writeSSE(out, "content_block_delta", map[string]any{"type": "content_block_delta", "index": s.toolBlocks[idx], "delta": map[string]any{"type": "input_json_delta", "partial_json": args}})
			}
		}
		if reason := asString(choice["finish_reason"]); reason != "" {
			s.stopReason = chatFinishToAnthropic(reason)
		}
	}
}

func (s *chatToMessagesStream) ensureStarted(out *bytes.Buffer, chunk map[string]any) {
	if s.started {
		return
	}
	s.started = true
	writeSSE(out, "message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": "msg_" + strings.TrimPrefix(firstNonEmpty(asString(chunk["id"]), newID("")), "chatcmpl-"), "type": "message", "role": "assistant",
		"model": firstNonEmpty(s.model, asString(chunk["model"])), "content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 0, "output_tokens": 0},
	}})
}

func (s *chatToMessagesStream) openKind(out *bytes.Buffer, kind string, block map[string]any) {
	if s.openBlock == kind {
		return
	}
	s.closeBlock(out)
	s.blockIndex = s.nextBlock
	s.nextBlock++
	s.openBlock = kind
	writeSSE(out, "content_block_start", map[string]any{"type": "content_block_start", "index": s.blockIndex, "content_block": block})
}

func (s *chatToMessagesStream) closeBlock(out *bytes.Buffer) {
	if s.openBlock == "" {
		return
	}
	writeSSE(out, "content_block_stop", map[string]any{"type": "content_block_stop", "index": s.blockIndex})
	s.openBlock = ""
}

func (s *chatToMessagesStream) finish(out *bytes.Buffer) {
	if s.finished || !s.started {
		return
	}
	s.finished = true
	s.closeBlock(out)
	stop := s.stopReason
	if stop == "" {
		stop = "end_turn"
	}
	cached := s.cachedTokens
	if cached > s.inputTokens {
		cached = 0
	}
	usage := map[string]any{"input_tokens": s.inputTokens - cached, "output_tokens": s.outputTokens}
	if cached > 0 {
		usage["cache_read_input_tokens"] = cached
	}
	writeSSE(out, "message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": usage})
	writeSSE(out, "message_stop", map[string]any{"type": "message_stop"})
}

// ---- 共享流式工具 ----

func writeSSE(out *bytes.Buffer, event string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	if event != "" {
		out.WriteString("event: ")
		out.WriteString(event)
		out.WriteByte('\n')
	}
	out.WriteString("data: ")
	out.Write(data)
	out.WriteString("\n\n")
}

// lineTransformer 逐行读取上游 SSE，经 handle 转换后输出；EOF 时调用 finish 收尾。
type lineTransformer struct {
	upstream io.ReadCloser
	reader   *bufio.Reader
	handle   func(line []byte, out *bytes.Buffer)
	finish   func(out *bytes.Buffer)
	out      bytes.Buffer
	done     bool
	err      error
}

func newLineTransformer(upstream io.ReadCloser, handle func([]byte, *bytes.Buffer), finish func(*bytes.Buffer)) io.ReadCloser {
	return &lineTransformer{upstream: upstream, reader: bufio.NewReaderSize(upstream, 64*1024), handle: handle, finish: finish}
}

func (t *lineTransformer) Read(p []byte) (int, error) {
	for t.out.Len() == 0 {
		if t.done {
			return 0, t.err
		}
		line, err := t.reader.ReadBytes('\n')
		if len(line) > 0 {
			t.handle(line, &t.out)
		}
		if err != nil {
			t.done = true
			if err == io.EOF {
				t.finish(&t.out)
			}
			t.err = err
		}
	}
	return t.out.Read(p)
}

func (t *lineTransformer) Close() error { return t.upstream.Close() }

func firstOf(items []any) any {
	if len(items) == 0 {
		return nil
	}
	return items[0]
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func newID(prefix string) string {
	return prefix + fmt.Sprintf("%x", time.Now().UnixNano())
}
