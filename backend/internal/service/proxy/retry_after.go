package proxy

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	minRetryAfterBlock = time.Second
	maxRetryAfterBlock = time.Hour
)

// retryAfterHeaders 按优先级检查的限流解除提示头。
// - Retry-After：秒数或 HTTP-Date（RFC 9110）
// - x-ratelimit-reset-requests / -tokens：OpenAI 风格的 Go duration（如 "1s"、"6m0s"、"20ms"）
// - anthropic-ratelimit-*-reset：RFC 3339 时间
var retryAfterHeaders = []string{
	"Retry-After",
	"Retry-After-Ms",
	"X-Ratelimit-Reset-Requests",
	"X-Ratelimit-Reset-Tokens",
	"Anthropic-Ratelimit-Requests-Reset",
	"Anthropic-Ratelimit-Tokens-Reset",
	"Anthropic-Ratelimit-Input-Tokens-Reset",
	"Anthropic-Ratelimit-Output-Tokens-Reset",
}

// parseRetryAfter 解析上游限流响应中的解除时间，返回需要等待的时长。
// 多个头同时存在时取最长值；无法解析或不存在时返回 0。结果被限制在 [1s, 1h]。
func parseRetryAfter(header http.Header, now time.Time) time.Duration {
	if header == nil {
		return 0
	}
	var longest time.Duration
	for _, name := range retryAfterHeaders {
		value := strings.TrimSpace(header.Get(name))
		if value == "" {
			continue
		}
		if d := parseRetryAfterValue(name, value, now); d > longest {
			longest = d
		}
	}
	if longest <= 0 {
		return 0
	}
	if longest < minRetryAfterBlock {
		return minRetryAfterBlock
	}
	if longest > maxRetryAfterBlock {
		return maxRetryAfterBlock
	}
	return longest
}

func parseRetryAfterValue(name, value string, now time.Time) time.Duration {
	switch strings.ToLower(name) {
	case "retry-after-ms":
		if ms, err := strconv.ParseFloat(value, 64); err == nil && ms > 0 {
			return time.Duration(ms * float64(time.Millisecond))
		}
		return 0
	case "retry-after":
		if secs, err := strconv.ParseFloat(value, 64); err == nil {
			if secs <= 0 {
				return 0
			}
			return time.Duration(secs * float64(time.Second))
		}
		if at, err := http.ParseTime(value); err == nil {
			return at.Sub(now)
		}
		return 0
	}
	if d, err := time.ParseDuration(value); err == nil {
		return d
	}
	if secs, err := strconv.ParseFloat(value, 64); err == nil {
		return time.Duration(secs * float64(time.Second))
	}
	if at, err := time.Parse(time.RFC3339, value); err == nil {
		return at.Sub(now)
	}
	return 0
}
