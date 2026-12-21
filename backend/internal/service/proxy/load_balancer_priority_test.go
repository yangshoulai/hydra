package proxy

import (
	"testing"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
)

func TestTopPriorityCandidates(t *testing.T) {
	mk := func(id uint, priority int) *modelRouteCandidate {
		return &modelRouteCandidate{config: models.ChannelModelConfig{ID: id, Priority: priority}}
	}
	got := topPriorityCandidates([]*modelRouteCandidate{mk(1, 0), mk(2, 10), mk(3, 10), mk(4, -5)})
	if len(got) != 2 || got[0].config.ID != 2 || got[1].config.ID != 3 {
		t.Fatalf("unexpected top tier: %+v", got)
	}
	uniform := []*modelRouteCandidate{mk(1, 0), mk(2, 0)}
	if len(topPriorityCandidates(uniform)) != 2 {
		t.Fatal("uniform priority should keep all")
	}
	if len(topPriorityCandidates(nil)) != 0 {
		t.Fatal("empty input")
	}
}

func TestUpstreamEndpointType(t *testing.T) {
	cfg := models.ChannelModelConfig{ProtocolMap: map[string]string{
		endpoint.TypeAnthropicMessages: endpoint.TypeOpenAIChatCompletions,
		endpoint.TypeOpenAIResponses:   endpoint.TypeOpenAIChatCompletions, // 不支持的组合
	}}
	if got := upstreamEndpointType(cfg, endpoint.TypeAnthropicMessages); got != endpoint.TypeOpenAIChatCompletions {
		t.Fatalf("got %q", got)
	}
	if got := upstreamEndpointType(cfg, endpoint.TypeOpenAIResponses); got != "" {
		t.Fatalf("unsupported conversion must be ignored, got %q", got)
	}
	if got := upstreamEndpointType(cfg, endpoint.TypeOpenAIChatCompletions); got != "" {
		t.Fatalf("unmapped type must pass through, got %q", got)
	}
}
