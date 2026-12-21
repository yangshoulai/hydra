package proxy

import (
	"net/http"
	"testing"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		header http.Header
		want   time.Duration
	}{
		{"none", http.Header{}, 0},
		{"seconds", http.Header{"Retry-After": {"20"}}, 20 * time.Second},
		{"http-date", http.Header{"Retry-After": {now.Add(90 * time.Second).Format(http.TimeFormat)}}, 90 * time.Second},
		{"ms", http.Header{"Retry-After-Ms": {"2500"}}, 2500 * time.Millisecond},
		{"openai duration", http.Header{"X-Ratelimit-Reset-Requests": {"6m0s"}}, 6 * time.Minute},
		{"anthropic rfc3339", http.Header{"Anthropic-Ratelimit-Tokens-Reset": {now.Add(45 * time.Second).Format(time.RFC3339)}}, 45 * time.Second},
		{"longest wins", http.Header{"Retry-After": {"5"}, "X-Ratelimit-Reset-Tokens": {"30s"}}, 30 * time.Second},
		{"min clamp", http.Header{"X-Ratelimit-Reset-Tokens": {"20ms"}}, time.Second},
		{"max clamp", http.Header{"Retry-After": {"86400"}}, time.Hour},
		{"garbage", http.Header{"Retry-After": {"soon"}}, 0},
		{"past date", http.Header{"Retry-After": {now.Add(-time.Minute).Format(http.TimeFormat)}}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseRetryAfter(tc.header, now); got != tc.want {
				t.Fatalf("parseRetryAfter = %v, want %v", got, tc.want)
			}
		})
	}
}
