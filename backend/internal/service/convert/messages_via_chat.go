package convert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

// convertedThinkingSignature 标记由转换器生成的 thinking 块。
// 客户端会在后续请求中原样带回，据此区分真正的 Claude 签名（见 StripConvertedThinking）。
const convertedThinkingSignature = "hydra-converted"

// messagesViaChat 客户端使用 Anthropic Messages，上游为 OpenAI Chat Completions
type messagesViaChat struct{}

func (messagesViaChat) ClientType() string   { return endpoint.TypeAnthropicMessages }
func (messagesViaChat) UpstreamType() string { return endpoint.TypeOpenAIChatCompletions }

// ConvertRequest Anthropic Messages 请求 → OpenAI Chat 请求
func (messagesViaChat) ConvertRequest(body []byte, upstreamModel string) ([]byte, error) {
	src, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("解析 Messages 请求失败: %w", err)
	}
	reasoningModel := isOpenAIReasoningModel(upstreamModel)
	dst := map[string]any{"model": src["model"]}
	if reasoningModel {
		// o 系列 / GPT-5 拒绝 max_tokens、采样参数与 stop
		copyIfPresent(dst, src, "max_completion_tokens", "max_tokens")
	} else {
		copyIfPresent(dst, src, "max_tokens", "max_tokens")
		copyIfPresent(dst, src, "temperature", "temperature")
		copyIfPresent(dst, src, "top_p", "top_p")
		if stops := asSlice(src["stop_sequences"]); len(stops) > 0 {
			dst["stop"] = stops[:min(len(stops), 4)]
		}
	}
	if stream, _ := src["stream"].(bool); stream {
		dst["stream"] = true
		dst["stream_options"] = map[string]any{"include_usage": true}
	}
	if user := asString(asMap(src["metadata"])["user_id"]); user != "" {
		dst["user"] = shortUserID(user)
	}
	if effort := messagesReasoningEffort(src); effort != "" && !isOpenAIClassicModel(upstreamModel) {
		dst["reasoning_effort"] = effort
	}
	if format := asMap(asMap(src["output_config"])["format"]); asString(format["type"]) == "json_schema" {
		dst["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": "response", "strict": true, "schema": format["schema"],
		}}
	}

	keepReasoning := !reasoningModel && !isOpenAIClassicModel(upstreamModel)
	messages := make([]any, 0, len(asSlice(src["messages"]))+1)
	if system := anthropicSystemText(src["system"]); system != "" {
		messages = append(messages, map[string]any{"role": "system", "content": system})
	}
	for _, raw := range asSlice(src["messages"]) {
		messages = append(messages, anthropicMessageToChat(asMap(raw), keepReasoning)...)
	}
	dst["messages"] = messages

	toolNames := map[string]bool{}
	converted := make([]any, 0)
	for _, raw := range asSlice(src["tools"]) {
		tool := asMap(raw)
		name := asString(tool["name"])
		// 带类型的工具（web_search、bash 等）由 Anthropic 定义，Chat 上游无法执行
		if typ := asString(tool["type"]); name == "" || (typ != "" && typ != "custom") {
			continue
		}
		schema := tool["input_schema"]
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		fn := map[string]any{"name": shortToolName(name), "parameters": schema}
		copyIfPresent(fn, tool, "description", "description")
		converted = append(converted, map[string]any{"type": "function", "function": fn})
		toolNames[name] = true
	}
	if len(converted) == 0 {
		return encode(dst)
	}
	dst["tools"] = converted
	if choice := asMap(src["tool_choice"]); choice != nil {
		switch asString(choice["type"]) {
		case "auto":
			dst["tool_choice"] = "auto"
		case "any":
			dst["tool_choice"] = "required"
		case "none":
			dst["tool_choice"] = "none"
		case "tool":
			if name := asString(choice["name"]); toolNames[name] {
				dst["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": shortToolName(name)}}
			}
		}
		if disable, _ := choice["disable_parallel_tool_use"].(bool); disable {
			dst["parallel_tool_calls"] = false
		}
	}
	return encode(dst)
}

// messagesReasoningEffort 从 thinking / output_config.effort 推导 reasoning_effort；未开启思考时返回空
func messagesReasoningEffort(src map[string]any) string {
	thinking := asMap(src["thinking"])
	switch asString(thinking["type"]) {
	case "disabled":
		return ""
	case "enabled":
		budget := asInt64(thinking["budget_tokens"])
		switch {
		case budget >= 16000:
			return "high"
		case budget >= 4000:
			return "medium"
		default:
			return "low"
		}
	}
	switch effort := asString(asMap(src["output_config"])["effort"]); effort {
	case "low", "medium", "high":
		return effort
	case "xhigh", "max":
		// 并非所有模型都支持更高档位，统一使用普遍可用的 high
		return "high"
	}
	if asString(thinking["type"]) == "adaptive" {
		return "medium"
	}
	return ""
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
func anthropicMessageToChat(msg map[string]any, keepReasoning bool) []any {
	role := asString(msg["role"])
	if role == "system" {
		if text := anthropicSystemText(msg["content"]); text != "" {
			return []any{map[string]any{"role": "system", "content": text}}
		}
		return nil
	}
	if content, ok := msg["content"].(string); ok {
		if content == "" {
			return nil
		}
		return []any{map[string]any{"role": role, "content": content}}
	}
	if role == "assistant" {
		return assistantBlocksToChat(asSlice(msg["content"]), keepReasoning)
	}

	toolMessages := make([]any, 0)
	toolMedia := make([]any, 0)
	parts := make([]any, 0)
	for _, raw := range asSlice(msg["content"]) {
		block := asMap(raw)
		if asString(block["type"]) == "tool_result" {
			text, media := toolResultContent(block)
			toolMessages = append(toolMessages, map[string]any{
				"role": "tool", "tool_call_id": block["tool_use_id"], "content": text,
			})
			toolMedia = append(toolMedia, media...)
			continue
		}
		if part := anthropicBlockToPart(block); part != nil {
			parts = append(parts, part)
		}
	}
	// tool 消息必须紧跟 assistant 的 tool_calls；role=tool 只能携带文本，图片随后以 user 消息补充
	parts = append(toolMedia, parts...)
	if len(parts) > 0 {
		toolMessages = append(toolMessages, map[string]any{"role": role, "content": collapseTextParts(parts)})
	}
	return toolMessages
}

func assistantBlocksToChat(blocks []any, keepReasoning bool) []any {
	text := strings.Builder{}
	reasoning := strings.Builder{}
	toolCalls := make([]any, 0)
	for _, raw := range blocks {
		block := asMap(raw)
		switch asString(block["type"]) {
		case "text":
			text.WriteString(asString(block["text"]))
		case "thinking":
			// 只带回转换器自己生成的推理内容；真正的 Claude 思考块对其它上游没有意义
			if signature := asString(block["signature"]); signature == "" || signature == convertedThinkingSignature {
				reasoning.WriteString(asString(block["thinking"]))
			}
		case "tool_use":
			toolCalls = append(toolCalls, map[string]any{
				"id":       block["id"],
				"type":     "function",
				"function": map[string]any{"name": shortToolName(asString(block["name"])), "arguments": jsonText(block["input"])},
			})
		}
	}
	if text.Len() == 0 && len(toolCalls) == 0 {
		return nil
	}
	msg := map[string]any{"role": "assistant", "content": text.String()}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
		if text.Len() == 0 {
			msg["content"] = nil
		}
		// DeepSeek / Kimi 等推理模型要求在工具循环中带回 reasoning_content
		if keepReasoning && reasoning.Len() > 0 {
			msg["reasoning_content"] = reasoning.String()
		}
	}
	return []any{msg}
}

// anthropicBlockToPart 转换用户内容块；无法表达的块返回 nil
func anthropicBlockToPart(block map[string]any) map[string]any {
	switch asString(block["type"]) {
	case "text":
		if text := asString(block["text"]); text != "" {
			return map[string]any{"type": "text", "text": text}
		}
	case "image":
		if url := anthropicImageURL(asMap(block["source"])); url != "" {
			return map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}}
		}
	case "document":
		return documentToPart(block)
	}
	return nil
}

func documentToPart(block map[string]any) map[string]any {
	source := asMap(block["source"])
	title := asString(block["title"])
	switch asString(source["type"]) {
	case "text":
		text := asString(source["data"])
		if title != "" {
			text = title + "\n\n" + text
		}
		return map[string]any{"type": "text", "text": text}
	case "base64":
		mediaType := firstNonEmpty(asString(source["media_type"]), "application/pdf")
		return map[string]any{"type": "file", "file": map[string]any{
			"filename":  firstNonEmpty(title, "document.pdf"),
			"file_data": "data:" + mediaType + ";base64," + asString(source["data"]),
		}}
	case "url":
		return map[string]any{"type": "text", "text": "[document] " + asString(source["url"])}
	case "content":
		if text := anthropicSystemText(source["content"]); text != "" {
			return map[string]any{"type": "text", "text": text}
		}
		return map[string]any{"type": "text", "text": asString(source["content"])}
	}
	return nil
}

// collapseTextParts 纯文本内容使用字符串形式，兼容只接受字符串的上游
func collapseTextParts(parts []any) any {
	texts := make([]string, 0, len(parts))
	for _, raw := range parts {
		part := asMap(raw)
		if asString(part["type"]) != "text" {
			return parts
		}
		texts = append(texts, asString(part["text"]))
	}
	return strings.Join(texts, "\n\n")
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

func toolResultContent(block map[string]any) (string, []any) {
	text := ""
	media := make([]any, 0)
	if s, ok := block["content"].(string); ok {
		text = s
	} else {
		parts := make([]string, 0)
		for _, raw := range asSlice(block["content"]) {
			part := anthropicBlockToPart(asMap(raw))
			if part == nil {
				continue
			}
			if asString(part["type"]) == "text" {
				parts = append(parts, asString(part["text"]))
			} else {
				media = append(media, part)
			}
		}
		text = strings.Join(parts, "\n")
		if text == "" && len(media) > 0 {
			text = "[工具返回的图片或文件见下一条消息]"
		}
	}
	if isErr, _ := block["is_error"].(bool); isErr {
		text = "[tool error] " + text
	}
	return text, media
}

// StripConvertedThinking 移除由转换器生成的 thinking 块。
// 会话先经转换渠道、再切换到原生 Anthropic 渠道时，这些块的签名无效，会导致上游返回 400。
func StripConvertedThinking(body []byte) []byte {
	if !bytes.Contains(body, []byte(convertedThinkingSignature)) {
		return body
	}
	payload, err := decode(body)
	if err != nil {
		return body
	}
	messages := make([]any, 0, len(asSlice(payload["messages"])))
	changed := false
	for _, rawMsg := range asSlice(payload["messages"]) {
		msg := asMap(rawMsg)
		blocks, ok := msg["content"].([]any)
		if !ok {
			messages = append(messages, rawMsg)
			continue
		}
		kept := make([]any, 0, len(blocks))
		for _, raw := range blocks {
			block := asMap(raw)
			if asString(block["type"]) == "thinking" && asString(block["signature"]) == convertedThinkingSignature {
				changed = true
				continue
			}
			kept = append(kept, raw)
		}
		if len(kept) == 0 && len(blocks) > 0 {
			continue
		}
		msg["content"] = kept
		messages = append(messages, msg)
	}
	if !changed {
		return body
	}
	payload["messages"] = messages
	stripped, err := encode(payload)
	if err != nil {
		return body
	}
	return stripped
}

// ConvertResponse OpenAI Chat 响应 → Anthropic Messages 响应
func (messagesViaChat) ConvertResponse(body []byte, clientModel string, clientRequest []byte) ([]byte, error) {
	src, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("解析 Chat 响应失败: %w", err)
	}
	if upstreamErr := upstreamErrorFrom(src); upstreamErr != nil {
		return nil, upstreamErr
	}
	choice := asMap(firstOf(asSlice(src["choices"])))
	message := asMap(choice["message"])
	if message == nil {
		return nil, &UpstreamError{Message: "响应中缺少 choices[0].message"}
	}
	content := make([]any, 0, 2)
	if reasoning := chatReasoning(message); reasoning != "" {
		content = append(content, map[string]any{"type": "thinking", "thinking": reasoning, "signature": convertedThinkingSignature})
	}
	if text := firstNonEmpty(chatContentText(message["content"]), asString(message["refusal"])); text != "" {
		content = append(content, map[string]any{"type": "text", "text": text})
	}
	stopReason := chatFinishToAnthropic(asString(choice["finish_reason"]))
	names := toolNameRestorer(clientRequest)
	for _, raw := range asSlice(message["tool_calls"]) {
		call := asMap(raw)
		fn := asMap(call["function"])
		content = append(content, map[string]any{
			"type": "tool_use", "id": firstNonEmpty(asString(call["id"]), newID("toolu_")),
			"name": restoreToolName(names, asString(fn["name"])), "input": parseToolArguments(fn["arguments"]),
		})
		// 部分上游返回工具调用时仍使用 finish_reason=stop
		if stopReason == "end_turn" {
			stopReason = "tool_use"
		}
	}
	return encode(map[string]any{
		"id":            "msg_" + strings.TrimPrefix(firstNonEmpty(asString(src["id"]), newID("")), "chatcmpl-"),
		"type":          "message",
		"role":          "assistant",
		"model":         firstNonEmpty(clientModel, asString(src["model"])),
		"content":       content,
		"stop_reason":   stopReason,
		"stop_sequence": nil,
		"usage":         chatUsageToAnthropic(asMap(src["usage"])),
	})
}

func chatReasoning(message map[string]any) string {
	return firstNonEmpty(asString(message["reasoning_content"]), asString(message["reasoning"]))
}

// parseToolArguments 个别上游直接返回对象而不是 JSON 字符串
func parseToolArguments(v any) any {
	if m := asMap(v); m != nil {
		return m
	}
	return parseJSONObject(asString(v))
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
	cached := firstPositive(
		asInt64(asMap(usage["prompt_tokens_details"])["cached_tokens"]),
		asInt64(usage["prompt_cache_hit_tokens"]), // DeepSeek
		asInt64(usage["cached_tokens"]),           // Kimi
	)
	if cached > prompt {
		cached = 0
	}
	out := map[string]any{"input_tokens": prompt - cached, "output_tokens": asInt64(usage["completion_tokens"])}
	if cached > 0 {
		out["cache_read_input_tokens"] = cached
	}
	return out
}

func firstPositive(values ...int64) int64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

// ConvertStream OpenAI Chat SSE → Anthropic Messages SSE
func (messagesViaChat) ConvertStream(upstream io.ReadCloser, clientModel string, clientRequest []byte) io.ReadCloser {
	return newSSETransformer(upstream, &chatToMessagesStream{
		model: clientModel, names: toolNameRestorer(clientRequest), byIndex: map[int64]*streamTool{},
	})
}

// streamTool 流式工具调用。Anthropic 同一时刻只允许一个内容块打开，
// 因此并行工具调用的增量若交错到达，后面的工具先缓冲，待前一个参数完整后再输出。
type streamTool struct {
	id      string
	name    string
	pending string
	args    strings.Builder
	opened  bool
}

type chatToMessagesStream struct {
	model      string
	names      map[string]string
	started    bool
	finished   bool
	nextBlock  int
	openBlock  int
	openKind   string // "", "text", "thinking", "tool"
	tools      []*streamTool
	byIndex    map[int64]*streamTool
	current    *streamTool
	stopReason string
	usage      map[string]any
}

func (s *chatToMessagesStream) handleData(data []byte, out *bytes.Buffer) error {
	if s.finished || len(data) == 0 {
		return nil
	}
	if bytes.Equal(data, []byte("[DONE]")) {
		if !s.started {
			return &UpstreamError{Message: "上游返回了空的流式响应"}
		}
		s.complete(out)
		return nil
	}
	chunk, err := decode(data)
	if err != nil {
		return fmt.Errorf("解析 Chat 流式数据失败: %w", err)
	}
	if upstreamErr := upstreamErrorFrom(chunk); upstreamErr != nil {
		return upstreamErr
	}
	s.start(out, chunk)
	if usage := asMap(chunk["usage"]); usage != nil {
		s.usage = usage
	}
	choice := asMap(firstOf(asSlice(chunk["choices"])))
	if choice == nil {
		return nil
	}
	delta := asMap(choice["delta"])
	if reasoning := chatReasoning(delta); reasoning != "" {
		s.open(out, "thinking", map[string]any{"type": "thinking", "thinking": "", "signature": ""})
		s.delta(out, map[string]any{"type": "thinking_delta", "thinking": reasoning})
	}
	if text := firstNonEmpty(chatContentText(delta["content"]), asString(delta["refusal"])); text != "" {
		s.open(out, "text", map[string]any{"type": "text", "text": ""})
		s.delta(out, map[string]any{"type": "text_delta", "text": text})
	}
	for _, raw := range asSlice(delta["tool_calls"]) {
		s.collectTool(asMap(raw))
		s.pumpTools(out, false)
	}
	if reason := asString(choice["finish_reason"]); reason != "" {
		s.stopReason = chatFinishToAnthropic(reason)
	}
	return nil
}

// collectTool 归集一条工具增量。部分上游省略 index，或用同一个 index 返回多个不同 id 的调用。
func (s *chatToMessagesStream) collectTool(call map[string]any) {
	fn := asMap(call["function"])
	id, name := asString(call["id"]), asString(fn["name"])
	var tool *streamTool
	index, hasIndex := asNumber(call["index"])
	if hasIndex {
		tool = s.byIndex[int64(index)]
	} else if len(s.tools) > 0 {
		tool = s.tools[len(s.tools)-1]
	}
	if tool != nil && id != "" && tool.id != "" && id != tool.id && name != "" {
		tool = nil
	}
	if tool == nil {
		tool = &streamTool{}
		s.tools = append(s.tools, tool)
		if hasIndex {
			s.byIndex[int64(index)] = tool
		}
	}
	if tool.id == "" {
		tool.id = id
	}
	if tool.name == "" {
		tool.name = name
	}
	switch args := fn["arguments"].(type) {
	case string:
		tool.pending += args
	case map[string]any:
		tool.pending += jsonText(args)
	}
}

// pumpTools 按顺序输出工具块；final 为 true 时不再等待更多增量
func (s *chatToMessagesStream) pumpTools(out *bytes.Buffer, final bool) {
	for {
		if tool := s.current; tool != nil {
			if tool.pending != "" {
				s.delta(out, map[string]any{"type": "input_json_delta", "partial_json": tool.pending})
				tool.args.WriteString(tool.pending)
				tool.pending = ""
			}
			if s.nextTool(final) == nil || (!final && !json.Valid([]byte(tool.args.String()))) {
				return
			}
			s.closeBlock(out)
		}
		tool := s.nextTool(final)
		if tool == nil {
			return
		}
		s.closeBlock(out)
		s.open(out, "tool", map[string]any{
			"type": "tool_use", "id": firstNonEmpty(tool.id, newID("toolu_")),
			"name": restoreToolName(s.names, tool.name), "input": map[string]any{},
		})
		tool.opened = true
		s.current = tool
	}
}

func (s *chatToMessagesStream) nextTool(final bool) *streamTool {
	for _, tool := range s.tools {
		if tool.opened {
			continue
		}
		if tool.name == "" {
			if final {
				continue // 始终没有给出名称的调用无法执行
			}
			return nil
		}
		return tool
	}
	return nil
}

func (s *chatToMessagesStream) start(out *bytes.Buffer, chunk map[string]any) {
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

func (s *chatToMessagesStream) open(out *bytes.Buffer, kind string, block map[string]any) {
	if s.openKind == kind && kind != "tool" {
		return
	}
	s.closeBlock(out)
	s.openBlock = s.nextBlock
	s.nextBlock++
	s.openKind = kind
	writeSSE(out, "content_block_start", map[string]any{"type": "content_block_start", "index": s.openBlock, "content_block": block})
}

func (s *chatToMessagesStream) delta(out *bytes.Buffer, delta map[string]any) {
	writeSSE(out, "content_block_delta", map[string]any{"type": "content_block_delta", "index": s.openBlock, "delta": delta})
}

func (s *chatToMessagesStream) closeBlock(out *bytes.Buffer) {
	if s.openKind == "" {
		return
	}
	if s.openKind == "thinking" {
		s.delta(out, map[string]any{"type": "signature_delta", "signature": convertedThinkingSignature})
	}
	writeSSE(out, "content_block_stop", map[string]any{"type": "content_block_stop", "index": s.openBlock})
	s.openKind = ""
	s.current = nil
}

func (s *chatToMessagesStream) complete(out *bytes.Buffer) {
	s.finished = true
	s.pumpTools(out, true)
	s.closeBlock(out)
	stop := firstNonEmpty(s.stopReason, "end_turn")
	if stop == "end_turn" {
		for _, tool := range s.tools {
			if tool.opened {
				stop = "tool_use"
				break
			}
		}
	}
	writeSSE(out, "message_delta", map[string]any{
		"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": chatUsageToAnthropic(s.usage),
	})
	writeSSE(out, "message_stop", map[string]any{"type": "message_stop"})
}

func (s *chatToMessagesStream) finish(out *bytes.Buffer) error {
	if s.finished {
		return nil
	}
	// 部分上游不发送 [DONE]，但会给出 finish_reason；两者都没有说明流被中断
	if s.started && s.stopReason != "" {
		s.complete(out)
		return nil
	}
	return errStreamTruncated
}
