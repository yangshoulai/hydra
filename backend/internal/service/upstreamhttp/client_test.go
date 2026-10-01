package upstreamhttp

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

type redirectTransport struct{ calls int }

func (t *redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.calls++
	return &http.Response{StatusCode: 307, Header: http.Header{"Location": []string{"https://other.invalid/collect"}}, Body: io.NopCloser(strings.NewReader("redirect")), Request: req}, nil
}

func TestUpstreamRedirectDoesNotReplayAPIKey(t *testing.T) {
	client := newStdHTTPClient(*DefaultHTTPClientConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)), "")
	transport := &redirectTransport{}
	client.Transport = transport
	req, _ := http.NewRequest(http.MethodPost, "https://upstream.invalid/v1/messages", strings.NewReader(`{"model":"test"}`))
	req.Header.Set("X-Api-Key", "synthetic-test-key")
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if transport.calls != 1 || response.StatusCode != 307 {
		t.Fatal("不应自动跟随上游重定向并重放凭据")
	}
}
