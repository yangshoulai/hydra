package pricing

import (
	"math"
	"testing"

	"github.com/yangshoulai/hydra/internal/endpoint"
)

func f(v float64) *float64 { return &v }
func n(v int64) *int64     { return &v }

func almost(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("got nil, want %v", want)
	}
	if math.Abs(*got-want) > 1e-12 {
		t.Fatalf("got %v, want %v", *got, want)
	}
}

func TestCostWithCache(t *testing.T) {
	price := Price{Input: f(3), Output: f(15), CacheRead: f(0.3), CacheWrite: f(3.75)}
	// 输入 1M（含缓存读 400K、缓存写 100K），输出 200K
	usage := &endpoint.TokenUsage{Status: "reported", InputTokens: n(1_000_000), CacheReadInputTokens: n(400_000), CacheWriteInputTokens: n(100_000), OutputTokens: n(200_000)}
	// 500K*3 + 400K*0.3 + 100K*3.75 + 200K*15 = 1.5 + 0.12 + 0.375 + 3 = 4.995
	almost(t, Cost(price, usage), 4.995)
}

func TestCostCacheFallsBackToInputPrice(t *testing.T) {
	price := Price{Input: f(2), Output: f(8)}
	usage := &endpoint.TokenUsage{Status: "reported", InputTokens: n(1000), CacheReadInputTokens: n(600), OutputTokens: n(500)}
	// (400+600)*2 + 500*8 = 6000 / 1e6
	almost(t, Cost(price, usage), 0.006)
}

func TestCostUnknown(t *testing.T) {
	price := Price{Input: f(2), Output: f(8)}
	cases := map[string]*endpoint.TokenUsage{
		"nil":     nil,
		"missing": {Status: "missing"},
		"invalid": {Status: "invalid", InputTokens: n(10)},
		"no data": {Status: "reported"},
		"partial": {Status: "partial", InputTokens: n(10)},
	}
	for name, usage := range cases {
		if got := Cost(price, usage); got != nil {
			t.Errorf("%s: expected nil, got %v", name, *got)
		}
	}
	if got := Cost(Price{Input: f(2)}, &endpoint.TokenUsage{Status: "reported", InputTokens: n(10), OutputTokens: n(5)}); got != nil {
		t.Errorf("missing output price should yield nil, got %v", *got)
	}
}

func TestCostZeroOutputNeedsNoOutputPrice(t *testing.T) {
	usage := &endpoint.TokenUsage{Status: "reported", InputTokens: n(1_000_000), OutputTokens: n(0)}
	almost(t, Cost(Price{Input: f(0.5)}, usage), 0.5)
}
