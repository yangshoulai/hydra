package endpoint

import (
	"bytes"
	"encoding/json"

	"math"
	"strings"
)

const maxUsageEventBytes = 2 << 20
const maxRawUsageBytes = 64 << 10

// UsageCollector 在读上游时采集用量，独立于调试开关和响应尾部缓存。
// 只由读取正文的 goroutine 写；读取结果前必须等待该 goroutine 退出。
type UsageCollector struct {
	protocol      string
	pending       []byte
	skipping      bool
	raw           map[string]any
	invalid       string
	ResponseID    string
	ResponseModel string
	ServiceTier   string
}

func NewUsageCollector(protocol string) *UsageCollector {
	return &UsageCollector{protocol: protocol, raw: make(map[string]any)}
}

func (c *UsageCollector) Feed(data []byte) {
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		part := data
		if i >= 0 {
			part = data[:i]
		}
		if !c.skipping {
			if len(c.pending)+len(part) > maxUsageEventBytes {
				c.pending = nil
				c.skipping = true
				c.invalid = "部分流事件超过采集上限"
			} else {
				c.pending = append(c.pending, part...)
			}
		}
		if i < 0 {
			return
		}
		if !c.skipping {
			c.consumeLine(c.pending)
		}
		c.pending = nil
		c.skipping = false
		data = data[i+1:]
	}
}

func (c *UsageCollector) consumeLine(line []byte) {
	line = bytes.TrimSpace(line)
	if !bytes.HasPrefix(line, []byte("data:")) {
		return
	}
	c.ObserveJSON(bytes.TrimSpace(line[5:]))
}

func (c *UsageCollector) ObserveJSON(data []byte) {
	if len(data) == 0 || bytes.Equal(data, []byte("[DONE]")) {
		return
	}
	var payload map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&payload) != nil {
		return
	}
	// 只使用协议规定的根对象，避免误采集模型生成内容中的 usage。
	target := payload
	if v, ok := payload["response"].(map[string]any); ok {
		target = v
	}
	if v, ok := payload["message"].(map[string]any); ok {
		target = v
	}
	if v, ok := target["id"].(string); ok && c.protocol == TypeOpenAIResponses {
		c.ResponseID = v
	}
	if v, ok := target["model"].(string); ok {
		c.ResponseModel = v
	}
	if v, ok := target["service_tier"].(string); ok {
		c.ServiceTier = v
	}
	if usage, ok := target["usage"].(map[string]any); ok {
		encoded, err := json.Marshal(usage)
		if err != nil || len(encoded) > maxRawUsageBytes {
			c.invalid = "用量片段超过采集上限"
			return
		}
		mergeUsage(c.raw, usage)
		if merged, _ := json.Marshal(c.raw); len(merged) > maxRawUsageBytes {
			c.raw = boundedUsage(c.raw)
			c.invalid = "原始用量扩展字段超过采集上限"
		}
	}
	// 部分 Rerank 服务（SiliconFlow、Cohere 兼容实现）把 token 用量放在 meta.tokens
	if c.protocol == TypeRerank && len(c.raw) == 0 {
		if meta, ok := target["meta"].(map[string]any); ok {
			if tokens, ok := meta["tokens"].(map[string]any); ok {
				mergeUsage(c.raw, tokens)
			}
		}
	}
}

// 扩展字段累计超限时只保留归一化所需的标量；同时裁剪嵌套扩展字段。
func boundedUsage(raw map[string]any) map[string]any {
	result := make(map[string]any)
	for key, value := range raw {
		if !knownUsageField(key) {
			continue
		}
		if nested, ok := value.(map[string]any); ok {
			details := make(map[string]any)
			for _, field := range []string{"cached_tokens", "reasoning_tokens", "text_tokens", "audio_tokens", "image_tokens", "ephemeral_5m_input_tokens", "ephemeral_1h_input_tokens"} {
				if number, ok := nested[field].(json.Number); ok && len(number.String()) <= 32 {
					details[field] = number
				}
			}
			result[key] = details
		} else if number, ok := value.(json.Number); ok && len(number.String()) <= 32 {
			result[key] = number
		}
	}
	return result
}

func mergeUsage(dst, src map[string]any) {
	for key, value := range src {
		if value == nil {
			continue
		}
		if nested, ok := value.(map[string]any); ok {
			target, ok := dst[key].(map[string]any)
			if !ok {
				target = make(map[string]any)
				dst[key] = target
			}
			mergeUsage(target, nested)
		} else {
			dst[key] = value
		}
	}
}

func (c *UsageCollector) Result() *TokenUsage {
	if len(c.pending) > 0 && !c.skipping {
		c.consumeLine(c.pending)
		c.pending = nil
	}
	u := &TokenUsage{SchemaVersion: 1, ParserVersion: 1, Protocol: c.protocol, Source: "upstream_usage", Status: "missing", Error: c.invalid}
	u.Normalization = "input_includes_cache;output_includes_reasoning;total=input+output"
	if c.protocol == TypeAnthropicMessages {
		u.Normalization = "input=input_tokens+cache_read_input_tokens+cache_creation_input_tokens;output_includes_reasoning;total=input+output"
	}
	if len(c.raw) == 0 {
		return u
	}
	raw, err := json.Marshal(c.raw)
	if err == nil && len(raw) <= maxRawUsageBytes {
		u.RawUsageJSON = string(raw)
	} else {
		u.Error = "原始用量超过采集上限"
	}
	count := func(source map[string]any, key string) *int64 {
		value, ok := source[key]
		if !ok || value == nil {
			return nil
		}
		n, ok := parseNumericToInt64(value)
		if !ok || n < 0 {
			u.Status = "invalid"
			u.Error = "用量字段不是非负整数：" + key
			return nil
		}
		return &n
	}
	inputKey, outputKey := "input_tokens", "output_tokens"
	if c.protocol == TypeOpenAIChatCompletions {
		inputKey, outputKey = "prompt_tokens", "completion_tokens"
	}
	u.InputTokens = count(c.raw, inputKey)
	u.OutputTokens = count(c.raw, outputKey)
	if c.protocol == TypeOpenAIEmbeddings || c.protocol == TypeRerank {
		// 只有输入的协议：输入取 prompt_tokens / input_tokens / total_tokens，输出缺省为 0
		for _, key := range []string{"prompt_tokens", "input_tokens", "total_tokens"} {
			if n := count(c.raw, key); n != nil {
				u.InputTokens = n
				break
			}
		}
		if u.OutputTokens == nil {
			zero := int64(0)
			u.OutputTokens = &zero
		}
	}
	inputDetails, _ := c.raw["input_tokens_details"].(map[string]any)
	if inputDetails == nil {
		inputDetails, _ = c.raw["prompt_tokens_details"].(map[string]any)
	}
	outputDetails, _ := c.raw["output_tokens_details"].(map[string]any)
	if outputDetails == nil {
		outputDetails, _ = c.raw["completion_tokens_details"].(map[string]any)
	}
	u.CacheReadInputTokens = count(inputDetails, "cached_tokens")
	u.ReasoningOutputTokens = count(outputDetails, "reasoning_tokens")
	u.InputTextTokens = count(inputDetails, "text_tokens")
	u.InputAudioTokens = count(inputDetails, "audio_tokens")
	u.InputImageTokens = count(inputDetails, "image_tokens")
	u.OutputTextTokens = count(outputDetails, "text_tokens")
	u.OutputAudioTokens = count(outputDetails, "audio_tokens")
	u.OutputImageTokens = count(outputDetails, "image_tokens")
	if c.protocol == TypeAnthropicMessages {
		u.InputUncachedTokens = u.InputTokens
		u.CacheReadInputTokens = count(c.raw, "cache_read_input_tokens")
		u.CacheWriteInputTokens = count(c.raw, "cache_creation_input_tokens")
		creation, _ := c.raw["cache_creation"].(map[string]any)
		u.CacheWrite5mInputTokens = count(creation, "ephemeral_5m_input_tokens")
		u.CacheWrite1hInputTokens = count(creation, "ephemeral_1h_input_tokens")
		// Messages 协议的缓存读写是输入的独立部分，未出现的可选缓存字段表示未使用缓存。
		if u.InputTokens != nil {
			for _, p := range []*int64{u.CacheReadInputTokens, u.CacheWriteInputTokens} {
				if p != nil {
					n := *u.InputTokens
					if *p > math.MaxInt64-n {
						u.Status = "invalid"
						u.Error = "输入用量溢出"
						break
					}
					sum := n + *p
					u.InputTokens = &sum
				}
			}
		}
	} else if u.InputTokens != nil && u.CacheReadInputTokens != nil && *u.CacheReadInputTokens <= *u.InputTokens {
		n := *u.InputTokens - *u.CacheReadInputTokens
		u.InputUncachedTokens = &n
	}
	for _, pair := range [][2]*int64{{u.CacheReadInputTokens, u.InputTokens}, {u.CacheWriteInputTokens, u.InputTokens}, {u.ReasoningOutputTokens, u.OutputTokens}, {u.CacheWrite5mInputTokens, u.CacheWriteInputTokens}, {u.CacheWrite1hInputTokens, u.CacheWriteInputTokens}, {u.InputTextTokens, u.InputTokens}, {u.InputAudioTokens, u.InputTokens}, {u.InputImageTokens, u.InputTokens}, {u.OutputTextTokens, u.OutputTokens}, {u.OutputAudioTokens, u.OutputTokens}, {u.OutputImageTokens, u.OutputTokens}} {
		if pair[0] != nil && pair[1] != nil && *pair[0] > *pair[1] {
			u.Status = "invalid"
			u.Error = "用量子项超过总量"
		}
	}
	if u.CacheWrite5mInputTokens != nil && u.CacheWrite1hInputTokens != nil && u.CacheWriteInputTokens != nil {
		if *u.CacheWrite5mInputTokens > *u.CacheWriteInputTokens || *u.CacheWrite1hInputTokens > *u.CacheWriteInputTokens-*u.CacheWrite5mInputTokens {
			u.Status = "invalid"
			u.Error = "缓存期限子项超过写入总量"
		}
	}
	if u.Status != "invalid" {
		if u.InputTokens != nil && u.OutputTokens != nil {
			if *u.OutputTokens > math.MaxInt64-*u.InputTokens {
				u.Status = "invalid"
				u.Error = "总用量溢出"
			} else {
				n := *u.InputTokens + *u.OutputTokens
				u.TotalTokens = &n
				u.Status = "reported"
			}
		} else {
			u.Status = "partial"
		}
		if u.Error != "" && u.Status == "reported" {
			u.Status = "partial"
		}
	}
	if reportedTotal := count(c.raw, "total_tokens"); reportedTotal != nil && u.TotalTokens != nil && *reportedTotal != *u.TotalTokens {
		u.Status = "invalid"
		u.Error = "上游总用量与归一化输入输出合计不一致"
	}
	return u
}

func ParseUsage(protocol, responseBody string, stream bool) *TokenUsage {
	c := NewUsageCollector(protocol)
	if stream {
		c.Feed([]byte(responseBody))
	} else {
		c.ObserveJSON([]byte(strings.TrimSpace(responseBody)))
	}
	return c.Result()
}

func knownUsageField(key string) bool {
	switch key {
	case "input_tokens", "output_tokens", "prompt_tokens", "completion_tokens", "total_tokens", "input_tokens_details", "output_tokens_details", "prompt_tokens_details", "completion_tokens_details", "cache_read_input_tokens", "cache_creation_input_tokens", "cache_creation":
		return true
	}
	return false
}
