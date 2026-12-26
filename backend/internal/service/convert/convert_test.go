package convert

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

func mustJSON(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("invalid json %s: %v", data, err)
	}
	return v
}

func TestMessagesToChatRequest(t *testing.T) {
	conv, _ := Get(endpoint.TypeAnthropicMessages, endpoint.TypeOpenAIChatCompletions)
	in := `{"model":"claude","max_tokens":100,"stream":true,"system":[{"type":"text","text":"be brief"}],
	"messages":[
	 {"role":"user","content":"hi"},
	 {"role":"assistant","content":[{"type":"text","text":"calling"},{"type":"tool_use","id":"tu1","name":"get","input":{"q":1}}]},
	 {"role":"user","content":[{"type":"tool_result","tool_use_id":"tu1","content":"42"},{"type":"text","text":"thanks"}]}
	],
	"tools":[{"name":"get","description":"d","input_schema":{"type":"object"}}],
	"tool_choice":{"type":"any"}}`
	out, err := conv.ConvertRequest([]byte(in), "")
	if err != nil {
		t.Fatal(err)
	}
	got := mustJSON(t, out)
	msgs := got["messages"].([]any)
	if len(msgs) != 5 {
		t.Fatalf("want 5 messages (system,user,assistant,tool,user), got %d: %s", len(msgs), out)
	}
	if msgs[0].(map[string]any)["role"] != "system" || msgs[3].(map[string]any)["role"] != "tool" {
		t.Fatalf("unexpected roles: %s", out)
	}
	call := msgs[2].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)
	if call["function"].(map[string]any)["arguments"] != `{"q":1}` {
		t.Fatalf("tool args not preserved: %v", call)
	}
	if got["tool_choice"] != "required" || got["stream_options"] == nil {
		t.Fatalf("tool_choice/stream_options wrong: %s", out)
	}
}

func TestChatToMessagesResponse(t *testing.T) {
	conv, _ := Get(endpoint.TypeAnthropicMessages, endpoint.TypeOpenAIChatCompletions)
	in := `{"id":"chatcmpl-1","model":"gpt","choices":[{"message":{"role":"assistant","content":"ok","tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"{\"a\":2}"}}]},"finish_reason":"tool_calls"}],
	"usage":{"prompt_tokens":10,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":4}}}`
	out, err := conv.ConvertResponse([]byte(in), "claude-x", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := mustJSON(t, out)
	if got["model"] != "claude-x" || got["stop_reason"] != "tool_use" {
		t.Fatalf("unexpected: %s", out)
	}
	usage := got["usage"].(map[string]any)
	if usage["input_tokens"].(float64) != 6 || usage["cache_read_input_tokens"].(float64) != 4 || usage["output_tokens"].(float64) != 5 {
		t.Fatalf("usage mapping wrong: %v", usage)
	}
	content := got["content"].([]any)
	if len(content) != 2 || content[1].(map[string]any)["input"].(map[string]any)["a"].(float64) != 2 {
		t.Fatalf("content wrong: %v", content)
	}
}

func TestChatStreamToMessagesStream(t *testing.T) {
	conv, _ := Get(endpoint.TypeAnthropicMessages, endpoint.TypeOpenAIChatCompletions)
	upstream := strings.Join([]string{
		`data: {"id":"chatcmpl-9","model":"gpt","choices":[{"delta":{"role":"assistant","content":"Hel"}}]}`,
		`data: {"choices":[{"delta":{"content":"lo"}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"f","arguments":"{\"a\""}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":":1}"}}]},"finish_reason":"tool_calls"}]}`,
		`data: {"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":7}}`,
		`data: [DONE]`, ``,
	}, "\n")
	rc := conv.ConvertStream(io.NopCloser(strings.NewReader(upstream)), "claude-x", nil)
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, want := range []string{
		"event: message_start", `"model":"claude-x"`,
		`"index":0,"type":"content_block_start"`, `"text":"Hel"`, `"text":"lo"`,
		"event: content_block_stop", `"type":"tool_use"`, `"partial_json":"{\"a\""`,
		`"stop_reason":"tool_use"`, `"output_tokens":7`, "event: message_stop",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("stream missing %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "event: message_stop") != 1 {
		t.Fatalf("message_stop should be emitted once:\n%s", out)
	}
	if !strings.Contains(out, `"content_block":{"id":"c1","input":{},"name":"f","type":"tool_use"},"index":1`) {
		t.Fatalf("tool block should be index 1:\n%s", out)
	}
}

func TestChatToMessagesRequest(t *testing.T) {
	conv, _ := Get(endpoint.TypeOpenAIChatCompletions, endpoint.TypeAnthropicMessages)
	in := `{"model":"gpt","stop":"END","reasoning_effort":"low","temperature":0.5,
	"messages":[
	 {"role":"system","content":"sys"},
	 {"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]},
	 {"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"{\"x\":1}"}}]},
	 {"role":"tool","tool_call_id":"c1","content":"r1"},
	 {"role":"user","content":"next"}
	],
	"tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object"}}}],"tool_choice":"auto"}`
	out, err := conv.ConvertRequest([]byte(in), "")
	if err != nil {
		t.Fatal(err)
	}
	got := mustJSON(t, out)
	if got["system"].([]any)[0].(map[string]any)["text"] != "sys" || got["max_tokens"].(float64) != 8192 || got["thinking"] != nil {
		t.Fatalf("system/max_tokens/thinking handling wrong: %s", out)
	}
	msgs := got["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("tool result and next user message should merge: %s", out)
	}
	last := msgs[2].(map[string]any)["content"].([]any)
	if last[0].(map[string]any)["type"] != "tool_result" || last[1].(map[string]any)["text"] != "next" {
		t.Fatalf("merged user content wrong: %v", last)
	}
	img := msgs[0].(map[string]any)["content"].([]any)[1].(map[string]any)["source"].(map[string]any)
	if img["media_type"] != "image/png" || img["data"] != "AAAA" {
		t.Fatalf("image source wrong: %v", img)
	}
}

func TestMessagesToChatResponseAndStream(t *testing.T) {
	conv, _ := Get(endpoint.TypeOpenAIChatCompletions, endpoint.TypeAnthropicMessages)
	resp := `{"id":"msg_1","model":"claude","content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"hi"}],"stop_reason":"max_tokens",
	"usage":{"input_tokens":5,"cache_read_input_tokens":10,"output_tokens":2}}`
	out, err := conv.ConvertResponse([]byte(resp), "gpt-x", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := mustJSON(t, out)
	choice := got["choices"].([]any)[0].(map[string]any)
	if choice["finish_reason"] != "length" || choice["message"].(map[string]any)["reasoning_content"] != "hmm" {
		t.Fatalf("response mapping wrong: %s", out)
	}
	if got["usage"].(map[string]any)["prompt_tokens"].(float64) != 15 {
		t.Fatalf("prompt tokens should include cache: %s", out)
	}

	upstream := strings.Join([]string{
		"event: message_start",
		`data: {"type":"message_start","message":{"id":"msg_2","model":"claude","usage":{"input_tokens":4,"output_tokens":0}}}`,
		"event: content_block_delta",
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"yo"}}`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t1","name":"f"}}`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{}"}}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":9}}`,
		`data: {"type":"message_stop"}`, ``,
	}, "\n")
	rc := conv.ConvertStream(io.NopCloser(strings.NewReader(upstream)), "gpt-x", []byte(`{"stream_options":{"include_usage":true}}`))
	data, _ := io.ReadAll(rc)
	s := string(data)
	for _, want := range []string{`"role":"assistant"`, `"content":"yo"`, `"id":"t1"`, `"finish_reason":"tool_calls"`, `"completion_tokens":9`, "data: [DONE]"} {
		if !strings.Contains(s, want) {
			t.Fatalf("stream missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "event:") {
		t.Fatalf("openai stream must not contain event lines:\n%s", s)
	}
}
