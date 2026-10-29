package modelcatalog

import (
	"testing"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
)

const fixture = `{
  "anthropic": {"id": "anthropic", "name": "Anthropic", "models": {
    "claude-opus-4-5": {"id": "claude-opus-4-5", "name": "Claude Opus 4.5", "reasoning": true, "tool_call": true,
      "modalities": {"input": ["text", "image"], "output": ["text"]}, "limit": {"context": 200000, "output": 64000},
      "cost": {"input": 5, "output": 25, "cache_read": 0.5}, "canonical_model_id": "anthropic/claude-opus-4-5"},
    "claude-legacy": {"id": "claude-legacy", "name": "Claude Legacy", "status": "deprecated",
      "modalities": {"input": ["text"], "output": ["text"]}, "limit": {"context": 100000, "output": 4096}}
  }},
  "openrouter": {"id": "openrouter", "name": "OpenRouter", "models": {
    "anthropic/claude-opus-4-5": {"id": "anthropic/claude-opus-4-5", "name": "Anthropic: Claude Opus 4.5",
      "modalities": {"input": ["text"], "output": ["text"]}, "limit": {"context": 1, "output": 1},
      "cost": {"input": 99, "output": 99}, "canonical_model_id": "anthropic/claude-opus-4-5"},
    "bytedance-seed/seed-2": {"id": "bytedance-seed/seed-2", "name": "Seed 2", "tool_call": true,
      "modalities": {"input": ["text"], "output": ["text"]}, "limit": {"context": 256000, "output": 32000},
      "canonical_model_id": "bytedance-seed/seed-2"},
    "openrouter/auto": {"id": "openrouter/auto", "name": "Auto Router",
      "modalities": {"input": ["text"], "output": ["text"]}, "limit": {"context": 1, "output": 1}}
  }},
  "vercel": {"id": "vercel", "name": "Vercel", "models": {
    "bytedance-seed/seed-2": {"id": "bytedance-seed/seed-2", "name": "Seed 2 (vercel)",
      "modalities": {"input": ["text"], "output": ["text"]}, "limit": {"context": 1, "output": 1},
      "canonical_model_id": "bytedance-seed/seed-2"}
  }}
}`

func parseFixture(t *testing.T) map[string]models.ModelCatalogEntry {
	t.Helper()
	entries, err := ParseModelsDev([]byte(fixture), time.Now())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	byID := make(map[string]models.ModelCatalogEntry, len(entries))
	for _, entry := range entries {
		byID[entry.ID] = entry
	}
	return byID
}

func TestParseModelsDevPrefersVendorSource(t *testing.T) {
	byID := parseFixture(t)
	if len(byID) != 3 {
		t.Fatalf("expected 3 entries (reseller-only model dropped), got %d: %v", len(byID), byID)
	}
	opus := byID["anthropic/claude-opus-4-5"]
	if opus.DisplayName != "Claude Opus 4.5" || opus.ContextWindow != 200000 {
		t.Fatalf("vendor source should win, got %+v", opus)
	}
	if opus.InputPrice == nil || *opus.InputPrice != 5 || opus.CacheWritePrice != nil {
		t.Fatalf("unexpected pricing: %+v", opus.ModelSpec)
	}
	if !opus.Reasoning || !opus.ToolCall || opus.VendorName != "Anthropic" || opus.ModelID != "claude-opus-4-5" {
		t.Fatalf("unexpected capabilities: %+v", opus)
	}
	if legacy := byID["anthropic/claude-legacy"]; legacy.Status != "deprecated" {
		t.Fatalf("vendor model without canonical id should be kept with status, got %+v", legacy)
	}
}

func TestParseModelsDevFallbackPriority(t *testing.T) {
	seed := parseFixture(t)["bytedance-seed/seed-2"]
	if seed.DisplayName != "Seed 2" {
		t.Fatalf("openrouter should be preferred over vercel, got %q", seed.DisplayName)
	}
	if seed.VendorName != "ByteDance Seed" {
		t.Fatalf("unexpected vendor name %q", seed.VendorName)
	}
}

func TestIndexMatch(t *testing.T) {
	entries := []models.ModelCatalogEntry{
		{ID: "openai/gpt-5", Vendor: "openai", ModelID: "gpt-5"},
		{ID: "meta/llama-4", Vendor: "meta", ModelID: "llama-4"},
		{ID: "nvidia/llama-4", Vendor: "nvidia", ModelID: "llama-4"},
	}
	idx := NewIndex(entries)
	linked := "nvidia/llama-4"
	cases := []struct {
		name, vendor string
		catalogID    *string
		want         string
	}{
		{"GPT-5", "", nil, "openai/gpt-5"},
		{"openai/gpt-5", "", nil, "openai/gpt-5"},
		{"custom/gpt-5", "", nil, "openai/gpt-5"},
		{"gpt-5", "anthropic", nil, ""},
		{"llama-4", "", nil, ""},
		{"llama-4", "meta", nil, "meta/llama-4"},
		{"anything", "", &linked, "nvidia/llama-4"},
		{"unknown", "", nil, ""},
	}
	for _, tc := range cases {
		got := idx.Match(tc.name, tc.vendor, tc.catalogID)
		gotID := ""
		if got != nil {
			gotID = got.ID
		}
		if gotID != tc.want {
			t.Errorf("Match(%q,%q) = %q, want %q", tc.name, tc.vendor, gotID, tc.want)
		}
	}
}

func TestApplyEntryReportsChanges(t *testing.T) {
	price := 1.5
	entry := &models.ModelCatalogEntry{ID: "openai/gpt-5", Vendor: "openai", ModelSpec: models.ModelSpec{DisplayName: "GPT-5", InputPrice: &price, InputModalities: models.StringList{"text"}}}
	model := &models.Model{Name: "gpt-5"}
	if !ApplyEntry(model, entry) {
		t.Fatal("first apply should change model")
	}
	if ApplyEntry(model, entry) {
		t.Fatal("second apply should be a no-op")
	}
	if model.Vendor != "openai" || model.CatalogID == nil || *model.CatalogID != "openai/gpt-5" {
		t.Fatalf("unexpected model %+v", model)
	}
}
