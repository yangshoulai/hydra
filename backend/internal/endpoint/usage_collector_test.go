package endpoint

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestUsageCollectorAnthropicMergesPartialEvents(t *testing.T) {
	c := NewUsageCollector(TypeAnthropicMessages)
	c.Feed([]byte("data: {\"message\":{\"usage\":{\"input_tokens\":100,\"cache_read_input_tokens\":40,\"cache_creation_input_tokens\":10}}}\n"))
	// 长流正文不会挤掉开头的用量。
	for i := 0; i < 3; i++ {
		c.Feed([]byte("data: {\"delta\":\"" + strings.Repeat("a", 1<<20) + "\"}\n"))
	}
	c.Feed([]byte("data: {\"usage\":{\"output_tokens\":25}}\n"))
	u := c.Result()
	if u.Status != "reported" || u.InputTokens == nil || *u.InputTokens != 150 || u.OutputTokens == nil || *u.OutputTokens != 25 || *u.InputUncachedTokens != 100 || *u.TotalTokens != 175 {
		t.Fatalf("合并后用量错误：%+v", u)
	}
}

func TestUsageCollectorOpenAISubtotalsAndUnknown(t *testing.T) {
	u := ParseUsage(TypeOpenAIResponses, `{"usage":{"input_tokens":100,"output_tokens":40,"input_tokens_details":{"cached_tokens":30},"output_tokens_details":{"reasoning_tokens":20}}}`, false)
	if u.Status != "reported" || *u.TotalTokens != 140 || *u.InputUncachedTokens != 70 || u.CacheWriteInputTokens != nil {
		t.Fatalf("缓存/推理不应重复加总：%+v", u)
	}
	missing := ParseUsage(TypeOpenAIResponses, `{}`, false)
	zero := ParseUsage(TypeOpenAIResponses, `{"usage":{"input_tokens":0,"output_tokens":0}}`, false)
	if missing.Status != "missing" || missing.InputTokens != nil || zero.Status != "reported" || *zero.TotalTokens != 0 {
		t.Fatal("必须区分未上报与真实零")
	}
	for _, raw := range []string{`{"input_tokens":-1,"output_tokens":1}`, `{"input_tokens":1.5,"output_tokens":1}`, `{"input_tokens":9223372036854775808}`, `{"input_tokens":1,"input_tokens_details":{"cached_tokens":2}}`} {
		if usage := ParseUsage(TypeOpenAIResponses, `{"usage":`+raw+`}`, false); usage.Status != "invalid" {
			t.Fatalf("应拒绝异常用量：%s %+v", raw, usage)
		}
	}
}

func TestUsageCollectorBoundsNestedExtensions(t *testing.T) {
	c := NewUsageCollector(TypeOpenAIResponses)
	for i := 0; i < 100; i++ {
		c.ObserveJSON([]byte(fmt.Sprintf(`{"usage":{"input_tokens":100,"output_tokens":20,"input_tokens_details":{"cached_tokens":10,"extension_%d":"%s"}}}`, i, strings.Repeat("x", 4000))))
		encoded, _ := json.Marshal(c.raw)
		if len(encoded) > maxRawUsageBytes {
			t.Fatal("合并的原始用量超过内存上限")
		}
	}
	u := c.Result()
	if u.Error == "" || u.InputTokens == nil || *u.InputTokens != 100 || *u.CacheReadInputTokens != 10 {
		t.Fatalf("裁剪时应保留已知用量并标明截断：%+v", u)
	}
}

func TestUsageInputOnlyProtocols(t *testing.T) {
	cases := []struct {
		protocol string
		body     string
		input    int64
	}{
		{TypeOpenAIEmbeddings, `{"data":[{"embedding":[0.1]}],"usage":{"prompt_tokens":8,"total_tokens":8}}`, 8},
		{TypeRerank, `{"results":[{"index":0}],"usage":{"total_tokens":12}}`, 12},
		{TypeRerank, `{"results":[{"index":0}],"meta":{"tokens":{"input_tokens":5,"output_tokens":0}}}`, 5},
	}
	for _, tc := range cases {
		u := ParseUsage(tc.protocol, tc.body, false)
		if u.Status != "reported" || u.InputTokens == nil || *u.InputTokens != tc.input || u.OutputTokens == nil || *u.OutputTokens != 0 {
			t.Fatalf("%s %s: unexpected usage %+v", tc.protocol, tc.body, u)
		}
	}
}

func TestSilentWAVHeader(t *testing.T) {
	wav := silentWAV(1)
	if string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || len(wav) != 44+32000 {
		t.Fatalf("unexpected wav header/len: %q %d", wav[:12], len(wav))
	}
}
