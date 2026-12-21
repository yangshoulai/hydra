package metrics

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrometheusExposition(t *testing.T) {
	p := NewPrometheus()
	first := int64(800)
	cost := 0.25
	p.ObserveRequest(RequestObservation{Endpoint: "OpenAIChatCompletions", Model: `gpt"x`, Channel: "c1", Outcome: "success",
		DurationMS: 1500, FirstContentMS: &first, Retries: 1, PromptTokens: 10, CompletionTokens: 5, CostUSD: &cost})
	var buf bytes.Buffer
	p.Write(&buf, []Gauge{{Name: "hydra_up", Help: "up", Value: 1}})
	out := buf.String()
	for _, want := range []string{
		`hydra_requests_total{endpoint="OpenAIChatCompletions",model="gpt\"x",channel="c1",outcome="success"} 1`,
		`hydra_tokens_total{model="gpt\"x",type="completion"} 5`,
		`hydra_request_duration_seconds_bucket{endpoint="OpenAIChatCompletions",model="gpt\"x",le="1"} 0`,
		`hydra_request_duration_seconds_bucket{endpoint="OpenAIChatCompletions",model="gpt\"x",le="2"} 1`,
		`hydra_first_content_seconds_count{model="gpt\"x"} 1`,
		`hydra_cost_usd_total{model="gpt\"x"} 0.25`,
		"# TYPE hydra_up gauge\nhydra_up 1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}
