package convert

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

// chatViaMessages 客户端使用 OpenAI Chat Completions，上游为 Anthropic Messages
type chatViaMessages struct{}

func (chatViaMessages) ClientType() string   { return endpoint.TypeOpenAIChatCompletions }
func (chatViaMessages) UpstreamType() string { return endpoint.TypeAnthropicMessages }

// ConvertRequest OpenAI Chat 请求 → Anthropic Messages 请求
func (chatViaMessages) ConvertRequest(body []byte, upstreamModel string) ([]byte, error) {
	src, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("解析 Chat 请求失败: %w", err)
	}
	profile := profileForClaude(upstreamModel)
	dst := map[string]any{"model": src["model"]}
	if stream, _ := src["stream"].(bool); stream {
		dst["stream"] = true
	}
	if user := asString(src["user"]); user != "" {
		dst["metadata"] = map[string]any{"user_id": user}
	}
	if stops := stopSequences(src["stop"]); len(stops) > 0 {
		dst["stop_sequences"] = stops
	}
	applySampling(dst, src, profile)

	systemBlocks, messages := chatMessagesToAnthropic(asSlice(src["messages"]))
	applyChatTools(dst, src)
	if choice := asMap(dst["tool_choice"]); profile.noForcedTool && choice != nil {
		// 新一代 Claude 拒绝强制工具选择，改为 auto 并在 system 中说明
		switch choice["type"] {
		case "any":
			choice["type"] = "auto"
			systemBlocks = append(systemBlocks, textBlock("You must call one of the provided tools in this turn."))
		case "tool":
			name := asString(choice["name"])
			choice["type"] = "auto"
			delete(choice, "name")
			systemBlocks = append(systemBlocks, textBlock("You must call the tool `"+name+"` in this turn."))
		}
	}
	if instruction := applyResponseFormat(dst, asMap(src["response_format"]), profile); instruction != "" {
		systemBlocks = append(systemBlocks, textBlock(instruction))
	}
	applyThinking(dst, src, profile, endsWithToolResult(messages))

	if len(systemBlocks) > 0 {
		dst["system"] = systemBlocks
	}
	dst["messages"] = messages
	return encode(dst)
}

func textBlock(text string) map[string]any {
	return map[string]any{"type": "text", "text": text}
}

// stopSequences Anthropic 拒绝仅含空白的停止序列
func stopSequences(v any) []any {
	items := asSlice(v)
	if s, ok := v.(string); ok {
		items = []any{s}
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		if s := asString(item); strings.TrimSpace(s) != "" {
			result = append(result, s)
		}
	}
	return result
}

// applySampling 复制采样参数：OpenAI 的 temperature 上限为 2，Anthropic 为 1
func applySampling(dst, src map[string]any, profile claudeProfile) {
	if profile.noSampling {
		return
	}
	copyIfPresent(dst, src, "temperature", "temperature")
	if n, ok := asNumber(src["temperature"]); ok && n > 1 {
		dst["temperature"] = 1
	}
	if _, exists := dst["temperature"]; !exists || !profile.singleSampling {
		copyIfPresent(dst, src, "top_p", "top_p")
	}
}

// applyThinking 根据 reasoning_effort 设置思考参数与 max_tokens
func applyThinking(dst, src map[string]any, profile claudeProfile, inToolLoop bool) {
	maxTokens := firstPositive(asInt64(src["max_completion_tokens"]), asInt64(src["max_tokens"]))
	explicitMax := maxTokens > 0
	if !explicitMax {
		maxTokens = profile.defaultMaxTokens
	}
	defer func() { dst["max_tokens"] = maxTokens }()

	effort := asString(src["reasoning_effort"])
	if profile.adaptive {
		switch effort {
		case "":
			return
		case "none", "minimal":
			if !profile.alwaysThinking {
				return // 4.6 ~ 4.8 省略 thinking 即不思考
			}
			effort = "low"
		case "xhigh":
			if !profile.xhighEffort {
				effort = "high"
			}
		case "low", "medium", "high", "max":
		default:
			return
		}
		dst["thinking"] = map[string]any{"type": "adaptive", "display": "summarized"}
		output := asMap(dst["output_config"])
		if output == nil {
			output = map[string]any{}
		}
		output["effort"] = effort
		dst["output_config"] = output
		delete(dst, "temperature") // 开启思考时不允许自定义采样参数
		delete(dst, "top_p")
		return
	}

	var budget int64
	switch effort {
	case "low":
		budget = 2048
	case "medium":
		budget = 8192
	case "high", "xhigh", "max":
		budget = 24576
	default:
		return
	}
	// 预算式思考不能与强制工具选择同时使用；工具循环中最后一条 assistant 消息必须带有思考块，而 Chat 协议不保留签名
	if choice := asMap(dst["tool_choice"]); choice["type"] == "any" || choice["type"] == "tool" || inToolLoop {
		return
	}
	dst["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
	if maxTokens <= budget {
		maxTokens = budget + 4096
	}
	delete(dst, "temperature")
	delete(dst, "top_p")
}

func endsWithToolResult(messages []any) bool {
	if len(messages) == 0 {
		return false
	}
	for _, raw := range asSlice(asMap(messages[len(messages)-1])["content"]) {
		if asString(asMap(raw)["type"]) == "tool_result" {
			return true
		}
	}
	return false
}

// applyResponseFormat 处理结构化输出；无法用参数表达时返回追加到 system 的说明
func applyResponseFormat(dst, format map[string]any, profile claudeProfile) string {
	switch asString(format["type"]) {
	case "json_object":
		return "Respond with a single valid JSON object only. Do not wrap it in Markdown code fences or add any other text."
	case "json_schema":
		spec := asMap(format["json_schema"])
		schema := asMap(spec["schema"])
		if schema == nil {
			return ""
		}
		// 原生结构化输出要求严格模式的 Schema（additionalProperties=false）
		if strict, _ := spec["strict"].(bool); strict && profile.structuredOutput {
			dst["output_config"] = map[string]any{"format": map[string]any{"type": "json_schema", "schema": schema}}
			return ""
		}
		return "Respond with a single valid JSON object only, without Markdown code fences or any other text. The object must conform to this JSON Schema:\n" + jsonText(schema)
	}
	return ""
}

// chatMessagesToAnthropic 拆出 system，并把连续同角色消息合并
func chatMessagesToAnthropic(source []any) (system []any, messages []any) {
	appendMessage := func(role string, blocks []any) {
		if len(blocks) == 0 {
			return
		}
		if n := len(messages); n > 0 {
			if last := asMap(messages[n-1]); last["role"] == role {
				last["content"] = append(last["content"].([]any), blocks...)
				return
			}
		}
		messages = append(messages, map[string]any{"role": role, "content": blocks})
	}
	for _, raw := range source {
		msg := asMap(raw)
		switch asString(msg["role"]) {
		case "system", "developer":
			system = append(system, chatContentBlocks(msg["content"])...)
		case "tool", "function":
			var content any = chatContentText(msg["content"])
			if parts := asSlice(msg["content"]); len(parts) > 0 {
				content = chatContentBlocks(parts)
			}
			appendMessage("user", []any{map[string]any{
				"type": "tool_result", "tool_use_id": anthropicToolID(asString(msg["tool_call_id"])), "content": content,
			}})
		case "assistant":
			blocks := chatContentBlocks(msg["content"])
			for _, rawCall := range asSlice(msg["tool_calls"]) {
				call := asMap(rawCall)
				fn := asMap(call["function"])
				blocks = append(blocks, map[string]any{
					"type": "tool_use", "id": anthropicToolID(firstNonEmpty(asString(call["id"]), newID("toolu_"))),
					"name": fn["name"], "input": parseToolArguments(fn["arguments"]),
				})
			}
			appendMessage("assistant", blocks)
		default:
			appendMessage("user", chatContentBlocks(msg["content"]))
		}
	}
	// tool_result 必须位于用户消息的最前面
	for _, raw := range messages {
		msg := asMap(raw)
		if msg["role"] == "user" {
			msg["content"] = toolResultsFirst(msg["content"].([]any))
		}
	}
	if messages == nil {
		messages = []any{}
	}
	return system, messages
}

func toolResultsFirst(blocks []any) []any {
	results := make([]any, 0, len(blocks))
	others := make([]any, 0)
	for _, raw := range blocks {
		if asString(asMap(raw)["type"]) == "tool_result" {
			results = append(results, raw)
		} else {
			others = append(others, raw)
		}
	}
	return append(results, others...)
}

func applyChatTools(dst, src map[string]any) {
	converted := make([]any, 0)
	for _, raw := range asSlice(src["tools"]) {
		tool := asMap(raw)
		fn := asMap(tool["function"])
		if asString(fn["name"]) == "" {
			continue
		}
		schema := asMap(fn["parameters"])
		if schema == nil {
			schema = map[string]any{}
		}
		if asString(schema["type"]) == "" {
			schema["type"] = "object"
		}
		item := map[string]any{"name": fn["name"], "input_schema": schema}
		copyIfPresent(item, fn, "description", "description")
		copyIfPresent(item, tool, "cache_control", "cache_control")
		converted = append(converted, item)
	}
	if len(converted) == 0 {
		return
	}
	dst["tools"] = converted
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
	if parallel, ok := src["parallel_tool_calls"].(bool); ok && !parallel {
		choice := asMap(dst["tool_choice"])
		if choice == nil {
			choice = map[string]any{"type": "auto"}
		}
		if choice["type"] != "none" {
			choice["disable_parallel_tool_use"] = true
			dst["tool_choice"] = choice
		}
	}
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

// chatContentBlocks 转换消息内容；Anthropic 拒绝仅含空白的文本块
func chatContentBlocks(v any) []any {
	if s, ok := v.(string); ok {
		if strings.TrimSpace(s) == "" {
			return []any{}
		}
		return []any{textBlock(s)}
	}
	blocks := make([]any, 0)
	for _, raw := range asSlice(v) {
		part := asMap(raw)
		var block map[string]any
		switch asString(part["type"]) {
		case "text", "input_text":
			if text := asString(part["text"]); strings.TrimSpace(text) != "" {
				block = textBlock(text)
			}
		case "refusal":
			if text := asString(part["refusal"]); strings.TrimSpace(text) != "" {
				block = textBlock(text)
			}
		case "image_url":
			url := firstNonEmpty(asString(asMap(part["image_url"])["url"]), asString(part["image_url"]))
			if source := sourceFromURL(url); source != nil {
				block = map[string]any{"type": "image", "source": source}
			}
		case "file":
			file := asMap(part["file"])
			if source := sourceFromURL(asString(file["file_data"])); source != nil {
				block = map[string]any{"type": "document", "source": source}
				copyIfPresent(block, file, "title", "filename")
			}
		}
		if block == nil {
			continue
		}
		// 部分客户端（OpenRouter 约定）在内容块上携带 cache_control，保留以命中提示词缓存
		copyIfPresent(block, part, "cache_control", "cache_control")
		blocks = append(blocks, block)
	}
	return blocks
}

func sourceFromURL(url string) map[string]any {
	if url == "" {
		return nil
	}
	if !strings.HasPrefix(url, "data:") {
		return map[string]any{"type": "url", "url": url}
	}
	header, data, ok := strings.Cut(strings.TrimPrefix(url, "data:"), ",")
	if !ok || data == "" {
		return nil
	}
	mediaType, _, _ := strings.Cut(header, ";")
	if mediaType == "image/jpg" {
		mediaType = "image/jpeg"
	}
	return map[string]any{"type": "base64", "media_type": mediaType, "data": data}
}

// ConvertResponse Anthropic Messages 响应 → OpenAI Chat 响应
func (chatViaMessages) ConvertResponse(body []byte, clientModel string, _ []byte) ([]byte, error) {
	src, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("解析 Messages 响应失败: %w", err)
	}
	if upstreamErr := upstreamErrorFrom(src); upstreamErr != nil {
		return nil, upstreamErr
	}
	content, ok := src["content"].([]any)
	if !ok {
		return nil, &UpstreamError{Message: "响应中缺少 content"}
	}
	text := strings.Builder{}
	reasoning := strings.Builder{}
	toolCalls := make([]any, 0)
	for _, raw := range content {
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
	return encode(map[string]any{
		"id":      "chatcmpl-" + strings.TrimPrefix(firstNonEmpty(asString(src["id"]), newID("")), "msg_"),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   firstNonEmpty(clientModel, asString(src["model"])),
		"choices": []any{map[string]any{
			"index": 0, "message": message, "logprobs": nil, "finish_reason": anthropicStopToChat(asString(src["stop_reason"])),
		}},
		"usage": anthropicUsageToChat(asMap(src["usage"])),
	})
}

func anthropicStopToChat(reason string) string {
	switch reason {
	case "max_tokens", "model_context_window_exceeded":
		return "length"
	case "tool_use":
		return "tool_calls"
	case "refusal", "schema_enforcement_failed":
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
	return map[string]any{
		"prompt_tokens": prompt, "completion_tokens": output, "total_tokens": prompt + output,
		"prompt_tokens_details": map[string]any{"cached_tokens": cacheRead},
	}
}

// ConvertStream Anthropic Messages SSE → OpenAI Chat SSE
func (chatViaMessages) ConvertStream(upstream io.ReadCloser, clientModel string, clientRequest []byte) io.ReadCloser {
	state := &messagesToChatStream{model: clientModel, created: time.Now().Unix(), tools: map[int64]*chatStreamTool{}}
	if req, err := decode(clientRequest); err == nil {
		state.includeUsage, _ = asMap(req["stream_options"])["include_usage"].(bool)
	}
	return newSSETransformer(upstream, state)
}

type chatStreamTool struct {
	index   int
	input   any // content_block_start 中携带的初始参数
	hasArgs bool
}

type messagesToChatStream struct {
	model        string
	id           string
	created      int64
	includeUsage bool
	roleSent     bool
	finished     bool
	tools        map[int64]*chatStreamTool // Anthropic 内容块索引 → 工具调用
	usage        map[string]any
	stopReason   string
}

func (s *messagesToChatStream) chunk(delta map[string]any, finish any) map[string]any {
	return map[string]any{
		"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.model,
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
	}
}

func (s *messagesToChatStream) emit(out *bytes.Buffer, delta map[string]any) {
	if s.id == "" {
		s.id = "chatcmpl-" + newID("")
	}
	if !s.roleSent {
		delta["role"] = "assistant"
		s.roleSent = true
	}
	writeSSE(out, "", s.chunk(delta, nil))
}

func (s *messagesToChatStream) emitArguments(out *bytes.Buffer, tool *chatStreamTool, args string) {
	tool.hasArgs = true
	s.emit(out, map[string]any{"tool_calls": []any{map[string]any{
		"index": tool.index, "function": map[string]any{"arguments": args},
	}}})
}

func (s *messagesToChatStream) handleData(data []byte, out *bytes.Buffer) error {
	if s.finished || len(data) == 0 {
		return nil
	}
	event, err := decode(data)
	if err != nil {
		return fmt.Errorf("解析 Messages 流式数据失败: %w", err)
	}
	if upstreamErr := upstreamErrorFrom(event); upstreamErr != nil {
		return upstreamErr
	}
	index := asInt64(event["index"])
	switch asString(event["type"]) {
	case "message_start":
		msg := asMap(event["message"])
		s.id = "chatcmpl-" + strings.TrimPrefix(firstNonEmpty(asString(msg["id"]), newID("")), "msg_")
		if s.model == "" {
			s.model = asString(msg["model"])
		}
		s.mergeUsage(asMap(msg["usage"]))
		s.emit(out, map[string]any{"content": ""})
	case "content_block_start":
		block := asMap(event["content_block"])
		switch asString(block["type"]) {
		case "tool_use":
			tool := &chatStreamTool{index: len(s.tools), input: block["input"]}
			s.tools[index] = tool
			s.emit(out, map[string]any{"tool_calls": []any{map[string]any{
				"index": tool.index, "id": block["id"], "type": "function",
				"function": map[string]any{"name": block["name"], "arguments": ""},
			}}})
		case "text":
			if text := asString(block["text"]); text != "" {
				s.emit(out, map[string]any{"content": text})
			}
		case "thinking":
			if text := asString(block["thinking"]); text != "" {
				s.emit(out, map[string]any{"reasoning_content": text})
			}
		}
	case "content_block_delta":
		delta := asMap(event["delta"])
		switch asString(delta["type"]) {
		case "text_delta":
			s.emit(out, map[string]any{"content": asString(delta["text"])})
		case "thinking_delta":
			if text := asString(delta["thinking"]); text != "" {
				s.emit(out, map[string]any{"reasoning_content": text})
			}
		case "input_json_delta":
			if args := asString(delta["partial_json"]); args != "" {
				if tool := s.tools[index]; tool != nil {
					s.emitArguments(out, tool, args)
				}
			}
		}
	case "content_block_stop":
		// 无参数工具不会产生 input_json_delta；补发 {}，否则客户端解析空字符串会失败
		if tool := s.tools[index]; tool != nil && !tool.hasArgs {
			s.emitArguments(out, tool, jsonText(tool.input))
		}
	case "message_delta":
		s.mergeUsage(asMap(event["usage"]))
		if reason := asString(asMap(event["delta"])["stop_reason"]); reason != "" {
			s.stopReason = reason
		}
	case "message_stop":
		s.complete(out)
	}
	return nil
}

func (s *messagesToChatStream) mergeUsage(usage map[string]any) {
	if s.usage == nil {
		s.usage = map[string]any{}
	}
	for k, v := range usage {
		if v != nil {
			s.usage[k] = v
		}
	}
}

func (s *messagesToChatStream) complete(out *bytes.Buffer) {
	s.finished = true
	if s.id == "" {
		s.id = "chatcmpl-" + newID("")
	}
	writeSSE(out, "", s.chunk(map[string]any{}, anthropicStopToChat(s.stopReason)))
	if s.includeUsage {
		writeSSE(out, "", map[string]any{
			"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.model,
			"choices": []any{}, "usage": anthropicUsageToChat(s.usage),
		})
	}
	out.WriteString("data: [DONE]\n\n")
}

func (s *messagesToChatStream) finish(out *bytes.Buffer) error {
	if s.finished {
		return nil
	}
	if s.stopReason != "" {
		s.complete(out)
		return nil
	}
	return errStreamTruncated
}
