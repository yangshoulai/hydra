package convert

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

func toChat(t *testing.T) Converter {
	t.Helper()
	conv, ok := Get(endpoint.TypeAnthropicMessages, endpoint.TypeOpenAIChatCompletions)
	if !ok {
		t.Fatal("converter missing")
	}
	return conv
}

func toMessages(t *testing.T) Converter {
	t.Helper()
	conv, ok := Get(endpoint.TypeOpenAIChatCompletions, endpoint.TypeAnthropicMessages)
	if !ok {
		t.Fatal("converter missing")
	}
	return conv
}

func convertRequest(t *testing.T, conv Converter, in, model string) (map[string]any, string) {
	t.Helper()
	out, err := conv.ConvertRequest([]byte(in), model)
	if err != nil {
		t.Fatal(err)
	}
	return mustJSON(t, out), string(out)
}

func readStream(conv Converter, upstream, clientRequest string) (string, error) {
	data, err := io.ReadAll(conv.ConvertStream(io.NopCloser(strings.NewReader(upstream)), "m", []byte(clientRequest)))
	return string(data), err
}

func TestMessagesToChatModelSpecificParams(t *testing.T) {
	in := `{"model":"x","max_tokens":100,"temperature":0.2,"top_p":0.9,"stop_sequences":["a","b","c","d","e"],
	"thinking":{"type":"adaptive"},"output_config":{"effort":"max","format":{"type":"json_schema","schema":{"type":"object"}}},
	"metadata":{"user_id":"` + strings.Repeat("u", 90) + `"},"messages":[{"role":"user","content":"hi"}]}`

	got, raw := convertRequest(t, toChat(t), in, "openai/gpt-5.1")
	if got["max_completion_tokens"] == nil || got["max_tokens"] != nil || got["temperature"] != nil || got["top_p"] != nil || got["stop"] != nil {
		t.Fatalf("reasoning model params wrong: %s", raw)
	}
	if got["reasoning_effort"] != "high" || got["response_format"].(map[string]any)["type"] != "json_schema" {
		t.Fatalf("effort/format not mapped: %s", raw)
	}
	if len(got["user"].(string)) != 64 {
		t.Fatalf("user should be shortened: %s", raw)
	}

	got, raw = convertRequest(t, toChat(t), in, "deepseek-chat")
	if got["max_tokens"] == nil || got["temperature"] == nil || len(got["stop"].([]any)) != 4 {
		t.Fatalf("generic params wrong: %s", raw)
	}
	got, raw = convertRequest(t, toChat(t), in, "gpt-4o")
	if got["reasoning_effort"] != nil {
		t.Fatalf("gpt-4o rejects reasoning_effort: %s", raw)
	}
}

func TestMessagesToChatHistoryAndTools(t *testing.T) {
	longName := "mcp__server__" + strings.Repeat("x", 70)
	in := `{"model":"x","max_tokens":10,"messages":[
	 {"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]},
	 {"role":"assistant","content":[{"type":"thinking","thinking":"mine","signature":"hydra-converted"},{"type":"thinking","thinking":"claude","signature":"real"},
	   {"type":"tool_use","id":"t1","name":"` + longName + `","input":{"id":12345678901234567890,"html":"<b>&"}}]},
	 {"role":"user","content":[{"type":"text","text":"after"},{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"r"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA"}}]}]},
	 {"role":"assistant","content":[{"type":"thinking","thinking":"only","signature":"real"}]},
	 {"role":"system","content":"mid"},
	 {"role":"user","content":[{"type":"document","title":"t.pdf","source":{"type":"base64","media_type":"application/pdf","data":"UEQ="}}]}
	],"tools":[{"name":"` + longName + `","input_schema":{"type":"object"}},{"type":"web_search_20260318","name":"web_search"}],
	"tool_choice":{"type":"tool","name":"web_search"}}`
	got, raw := convertRequest(t, toChat(t), in, "deepseek-reasoner")
	msgs := got["messages"].([]any)
	at := func(i int) map[string]any { return msgs[i].(map[string]any) }
	if len(msgs) != 6 {
		t.Fatalf("unexpected message count %d: %s", len(msgs), raw)
	}
	if at(0)["content"] != "a\n\nb" {
		t.Fatalf("text parts should collapse: %s", raw)
	}
	if at(1)["reasoning_content"] != "mine" || !strings.Contains(raw, `12345678901234567890`) || !strings.Contains(raw, `<b>&`) {
		t.Fatalf("reasoning / big integers / html not preserved: %s", raw)
	}
	if at(2)["role"] != "tool" || at(3)["role"] != "user" || at(3)["content"].([]any)[0].(map[string]any)["type"] != "image_url" {
		t.Fatalf("tool result image should follow as user message: %s", raw)
	}
	if at(4)["role"] != "system" || at(5)["content"].([]any)[0].(map[string]any)["type"] != "file" {
		t.Fatalf("system/document wrong: %s", raw)
	}
	tools := got["tools"].([]any)
	short := tools[0].(map[string]any)["function"].(map[string]any)["name"].(string)
	if len(tools) != 1 || len(short) != 64 || got["tool_choice"] != nil {
		t.Fatalf("tools wrong: %s", raw)
	}

	resp := `{"choices":[{"message":{"content":null,"tool_calls":[{"id":"c","function":{"name":"` + short + `","arguments":""}}]},"finish_reason":"stop"}]}`
	out, err := toChat(t).ConvertResponse([]byte(resp), "m", []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	back := mustJSON(t, out)
	if back["stop_reason"] != "tool_use" || back["content"].([]any)[0].(map[string]any)["name"] != longName {
		t.Fatalf("tool name / stop reason not restored: %s", out)
	}
}

func TestStripConvertedThinking(t *testing.T) {
	plain := []byte(`{"messages":[{"role":"user","content":"hi"}], "x": 1}`)
	if string(StripConvertedThinking(plain)) != string(plain) {
		t.Fatal("untouched body must be byte-identical")
	}
	in := `{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"a","signature":"hydra-converted"},{"type":"thinking","thinking":"b","signature":"real"},{"type":"text","text":"t"}]},
	{"role":"assistant","content":[{"type":"thinking","thinking":"a","signature":"hydra-converted"}]}]}`
	msgs := mustJSON(t, StripConvertedThinking([]byte(in)))["messages"].([]any)
	if len(msgs) != 1 || len(msgs[0].(map[string]any)["content"].([]any)) != 2 {
		t.Fatalf("unexpected: %v", msgs)
	}
}

func TestResponsesWithoutContentAreErrors(t *testing.T) {
	for _, body := range []string{`{"error":{"message":"quota exceeded","type":"insufficient_quota"}}`, `{"choices":[]}`, `{}`, `null`, `<html>`} {
		if _, err := toChat(t).ConvertResponse([]byte(body), "m", nil); err == nil {
			t.Fatalf("chat response %s should be an error", body)
		}
		if _, err := toMessages(t).ConvertResponse([]byte(body), "m", nil); err == nil {
			t.Fatalf("messages response %s should be an error", body)
		}
	}
}

func TestInterruptedStreamsAreErrors(t *testing.T) {
	chat := `data: {"id":"1","choices":[{"delta":{"content":"hi"}}]}` + "\n\n"
	out, err := readStream(toChat(t), chat, "")
	if !errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(out, "message_stop") || !strings.Contains(out, `"text":"hi"`) {
		t.Fatalf("truncated chat stream must fail after partial output: %v\n%s", err, out)
	}
	// 没有 [DONE] 但给出了 finish_reason 视为正常
	out, err = readStream(toChat(t), chat+`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`+"\n\n", "")
	if err != nil || !strings.Contains(out, "message_stop") {
		t.Fatalf("finish_reason should be enough: %v\n%s", err, out)
	}
	var upstreamErr *UpstreamError
	out, err = readStream(toChat(t), `{"error":{"message":"bad key"}}`, "")
	if !errors.As(err, &upstreamErr) || out != "" || upstreamErr.Message != "bad key" {
		t.Fatalf("plain JSON error should surface: %v %q", err, out)
	}
	if out, err = readStream(toChat(t), "data: [DONE]\n\n", ""); err == nil || out != "" {
		t.Fatalf("empty stream should fail without output: %v %q", err, out)
	}

	start := `data: {"type":"message_start","message":{"id":"msg_1"}}` + "\n\n"
	out, err = readStream(toMessages(t), start+`data: {"type":"error","error":{"type":"overloaded_error","message":"busy"}}`+"\n\n", "")
	if !errors.As(err, &upstreamErr) || strings.Contains(out, "[DONE]") {
		t.Fatalf("stream error must not look like a normal end: %v\n%s", err, out)
	}
	if out, err = readStream(toMessages(t), start, ""); !errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(out, "[DONE]") {
		t.Fatalf("truncated messages stream must fail: %v\n%s", err, out)
	}
}

func TestInterleavedToolCallsStaySequential(t *testing.T) {
	upstream := strings.Join([]string{
		`data: {"choices":[{"delta":{"reasoning_content":"think"}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"fa","arguments":"{\"x\""}},{"index":1,"id":"b","function":{"name":"fb","arguments":"{\"y\""}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":1,"function":{"arguments":":2}"}},{"index":0,"function":{"arguments":":1}"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":1,"id":"c","function":{"name":"fc","arguments":"{}"}}]},"finish_reason":"stop"}]}`,
		`data: [DONE]`, ``,
	}, "\n\n")
	out, err := readStream(toChat(t), upstream, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"signature":"hydra-converted"`, `"name":"fa"`, `"name":"fb"`, `"name":"fc"`, `"stop_reason":"tool_use"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s:\n%s", want, out)
		}
	}
	// 任意时刻只有一个内容块处于打开状态
	depth := 0
	for _, line := range strings.Split(out, "\n") {
		switch line {
		case "event: content_block_start":
			depth++
		case "event: content_block_stop":
			depth--
		case "event: content_block_delta":
			if depth != 1 {
				t.Fatalf("delta outside of open block:\n%s", out)
			}
		}
		if depth < 0 || depth > 1 {
			t.Fatalf("content blocks overlap:\n%s", out)
		}
	}
}

func TestChatToMessagesByClaudeGeneration(t *testing.T) {
	in := `{"model":"x","temperature":1.6,"top_p":0.5,"reasoning_effort":"xhigh","stop":["  ","END"],"tool_choice":"required",
	"messages":[{"role":"system","content":[{"type":"text","text":"s","cache_control":{"type":"ephemeral"}}]},{"role":"user","content":"hi"}],
	"tools":[{"type":"function","function":{"name":"f"}}],
	"response_format":{"type":"json_schema","json_schema":{"name":"n","strict":true,"schema":{"type":"object"}}}}`

	got, raw := convertRequest(t, toMessages(t), in, "claude-opus-5-6")
	if got["temperature"] != nil || got["top_p"] != nil || got["thinking"].(map[string]any)["type"] != "adaptive" {
		t.Fatalf("5.6 params wrong: %s", raw)
	}
	output := got["output_config"].(map[string]any)
	if output["effort"] != "xhigh" || output["format"] == nil || got["tool_choice"].(map[string]any)["type"] != "auto" {
		t.Fatalf("5.6 output_config/tool_choice wrong: %s", raw)
	}
	if !strings.Contains(raw, "cache_control") || !strings.Contains(raw, "must call one of the provided tools") {
		t.Fatalf("cache_control or tool instruction missing: %s", raw)
	}
	if got["max_tokens"].(float64) != 32000 || len(got["stop_sequences"].([]any)) != 1 {
		t.Fatalf("max_tokens/stop wrong: %s", raw)
	}

	got, raw = convertRequest(t, toMessages(t), in, "claude-sonnet-4-5-20250929")
	if got["temperature"].(float64) != 1 || got["top_p"] != nil || got["thinking"] != nil || got["tool_choice"].(map[string]any)["type"] != "any" {
		t.Fatalf("4.5 params wrong (forced tool excludes budget thinking): %s", raw)
	}

	free := `{"model":"x","reasoning_effort":"high","max_tokens":1000,"messages":[{"role":"user","content":"hi"}]}`
	got, raw = convertRequest(t, toMessages(t), free, "claude-sonnet-4-20250514")
	thinking := got["thinking"].(map[string]any)
	if thinking["type"] != "enabled" || got["max_tokens"].(float64) <= thinking["budget_tokens"].(float64) {
		t.Fatalf("budget thinking wrong: %s", raw)
	}
	got, _ = convertRequest(t, toMessages(t), `{"messages":[{"role":"user","content":"hi"}]}`, "claude-3-haiku-20240307")
	if got["max_tokens"].(float64) != 4096 {
		t.Fatalf("claude 3 output cap: %v", got["max_tokens"])
	}
}

func TestClaudeProfileVersions(t *testing.T) {
	cases := []struct {
		model                               string
		known, adaptive, noSampling, forced bool
	}{
		{"claude-opus-4-20250514", true, false, false, true},
		{"claude-opus-4-6", true, true, false, true},
		{"anthropic/claude-opus-4.7", true, true, true, true},
		{"us.anthropic.claude-sonnet-5-5", true, true, true, false},
		{"claude-haiku-5-5", true, true, true, true},
		{"claude-fable-5", true, true, true, true},
		{"claude-fable-5-1", true, true, true, false},
		{"claude-3-7-sonnet-latest", true, false, false, true},
		{"glm-5", false, false, false, true},
	}
	for _, c := range cases {
		p := profileForClaude(c.model)
		if p.known != c.known || p.adaptive != c.adaptive || p.noSampling != c.noSampling || p.noForcedTool == c.forced {
			t.Errorf("%s: unexpected profile %+v", c.model, p)
		}
	}
}

func TestMessagesStreamEmptyToolArguments(t *testing.T) {
	upstream := strings.Join([]string{
		`data: {"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":3,"cache_read_input_tokens":4}}}`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"t","name":"now","input":{}}}`,
		`data: {"type":"content_block_stop","index":0}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":2}}`,
		`data: {"type":"message_stop"}`, ``,
	}, "\n\n")
	out, err := readStream(toMessages(t), upstream, `{"stream_options":{"include_usage":true}}`)
	if err != nil || !strings.Contains(out, `"arguments":"{}"`) || !strings.Contains(out, `"prompt_tokens":7`) {
		t.Fatalf("%v\n%s", err, out)
	}
}
