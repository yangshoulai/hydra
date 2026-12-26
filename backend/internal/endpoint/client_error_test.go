package endpoint

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJoinURL(t *testing.T) {
	cases := map[string]string{
		"https://a.com":                     "https://a.com/v1/chat/completions",
		"https://a.com/":                    "https://a.com/v1/chat/completions",
		"https://a.com/v1/":                 "https://a.com/v1/chat/completions",
		"https://a.com/api/v3":              "https://a.com/api/v3/chat/completions",
		"https://a.com/v1beta/openai":       "https://a.com/v1beta/openai/chat/completions",
		"https://api.groq.com/openai":       "https://api.groq.com/openai/v1/chat/completions",
		"https://a.com/api/anthropic":       "https://a.com/api/anthropic/v1/chat/completions",
		" https://a.com/api/coding/paas/v4": "https://a.com/api/coding/paas/v4/chat/completions",
	}
	for base, want := range cases {
		if got := JoinURL(base, "/v1/chat/completions"); got != want {
			t.Errorf("JoinURL(%q) = %q, want %q", base, got, want)
		}
	}
}

func TestReplaceRequestModelKeepsPrecision(t *testing.T) {
	out, err := replaceRequestModel([]byte(`{"model":"a","tools":[{"id":12345678901234567890,"h":"<b>"}]}`), "application/json", "b")
	if err != nil || !strings.Contains(string(out), `12345678901234567890`) || !strings.Contains(string(out), `"<b>"`) || !strings.Contains(string(out), `"model":"b"`) {
		t.Fatalf("%v %s", err, out)
	}
}

func TestClientErrorFormats(t *testing.T) {
	e := ClientError{Status: http.StatusTooManyRequests, Message: "slow", TraceID: "t1"}
	if got := e.Payload(true); got["type"] != "error" || got["error"].(map[string]any)["type"] != "rate_limit_error" || got["request_id"] != "t1" {
		t.Fatalf("anthropic payload: %v", got)
	}
	if got := e.Payload(false)["error"].(map[string]any); got["type"] != "rate_limit_error" || got["message"] != "slow" {
		t.Fatalf("openai payload: %v", got)
	}
	if !UsesAnthropicFormat(httptest.NewRequest("POST", "/v1/messages", nil)) || UsesAnthropicFormat(httptest.NewRequest("POST", "/v1/chat/completions", nil)) {
		t.Fatal("protocol detection")
	}
	event := string(e.SSEEvent(TypeAnthropicMessages))
	if !strings.HasPrefix(event, "event: error\ndata: {") || !strings.HasSuffix(event, "\n\n") {
		t.Fatalf("sse event: %q", event)
	}
}

func TestErrorInSuccessBody(t *testing.T) {
	yes := []string{`{"error":{"message":"m"}}`, `{"error":"x"}`, `{"type":"error","error":{"message":"m"}}`, `{"error":{"message":"m"},"choices":[]}`}
	no := []string{`{"error":null,"output":[]}`, `{"choices":[{}],"error":{"message":"m"}}`, `{"id":1}`, `[DONE]`, `{"error":{"message":"m"},"output":[{}]}`}
	for _, body := range yes {
		if detail, ok := ErrorInSuccessBody([]byte(body)); !ok || detail.Message == "" {
			t.Errorf("%s should be an error", body)
		}
	}
	for _, body := range no {
		if _, ok := ErrorInSuccessBody([]byte(body)); ok {
			t.Errorf("%s should not be an error", body)
		}
	}
}
