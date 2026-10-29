package modelcatalog

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
)

// models.dev api.json 结构：{ "<provider>": { id, name, models: { "<model>": {...} } } }
type devProvider struct {
	ID     string              `json:"id"`
	Name   string              `json:"name"`
	Models map[string]devModel `json:"models"`
}

type devModel struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	Family           string `json:"family"`
	Attachment       bool   `json:"attachment"`
	Reasoning        bool   `json:"reasoning"`
	ToolCall         bool   `json:"tool_call"`
	StructuredOutput bool   `json:"structured_output"`
	OpenWeights      bool   `json:"open_weights"`
	Knowledge        string `json:"knowledge"`
	ReleaseDate      string `json:"release_date"`
	LastUpdated      string `json:"last_updated"`
	Status           string `json:"status"`
	CanonicalModelID string `json:"canonical_model_id"`
	Modalities       struct {
		Input  []string `json:"input"`
		Output []string `json:"output"`
	} `json:"modalities"`
	Limit struct {
		Context int64 `json:"context"`
		Output  int64 `json:"output"`
	} `json:"limit"`
	Cost *struct {
		Input      *float64 `json:"input"`
		Output     *float64 `json:"output"`
		CacheRead  *float64 `json:"cache_read"`
		CacheWrite *float64 `json:"cache_write"`
	} `json:"cost"`
}

// vendorNameOverrides 厂商展示名修正（models.dev 中部分名称带有站点后缀，或厂商本身不是独立 provider）
var vendorNameOverrides = map[string]string{
	"minimax":           "MiniMax",
	"zhipuai":           "Zhipu AI",
	"moonshotai":        "Moonshot AI",
	"alibaba":           "Alibaba",
	"amazon":            "Amazon",
	"baidu":             "Baidu",
	"bytedance-seed":    "ByteDance Seed",
	"tencent":           "Tencent",
	"microsoft":         "Microsoft",
	"ibm":               "IBM",
	"black-forest-labs": "Black Forest Labs",
	"arcee-ai":          "Arcee AI",
	"nousresearch":      "Nous Research",
	"meituan":           "Meituan",
	"baichuan":          "Baichuan",
	"inclusionai":       "inclusionAI",
	"openbmb":           "OpenBMB",
	"baai":              "BAAI",
	"voyageai":          "Voyage AI",
	"elevenlabs":        "ElevenLabs",
	"writer":            "Writer",
	"rekaai":            "Reka AI",
}

// fallbackSourcePriority 厂商自身未收录某模型时，优先采用的数据来源
var fallbackSourcePriority = []string{"openrouter", "vercel", "azure", "google-vertex", "amazon-bedrock"}

// ParseModelsDev 解析 models.dev 格式数据，产出按规范 ID 去重的模型库条目。
//
// 规则：
//   - 有 canonical_model_id 的条目按该 ID 归并；
//   - 无 canonical_model_id 的条目，仅当来自厂商自身（provider ID 即厂商标识）时收录；
//   - 同一规范 ID 的多个来源，优先采用厂商自身数据，其次按 fallbackSourcePriority，最后按 provider ID 字典序。
func ParseModelsDev(data []byte, syncedAt time.Time) ([]models.ModelCatalogEntry, error) {
	var providers map[string]devProvider
	if err := json.Unmarshal(data, &providers); err != nil {
		return nil, fmt.Errorf("解析模型库数据失败: %w", err)
	}
	if len(providers) == 0 {
		return nil, fmt.Errorf("模型库数据为空")
	}

	vendors := make(map[string]bool)
	for _, provider := range providers {
		for _, m := range provider.Models {
			if vendor, _, ok := splitCanonicalID(m.CanonicalModelID); ok {
				vendors[vendor] = true
			}
		}
	}

	type candidate struct {
		providerID string
		model      devModel
	}
	candidates := make(map[string]candidate)
	rank := func(providerID, vendor string) int {
		if providerID == vendor {
			return 0
		}
		for i, id := range fallbackSourcePriority {
			if providerID == id {
				return i + 1
			}
		}
		return len(fallbackSourcePriority) + 1
	}

	providerIDs := make([]string, 0, len(providers))
	for id := range providers {
		providerIDs = append(providerIDs, id)
	}
	sort.Strings(providerIDs)

	for _, providerID := range providerIDs {
		provider := providers[providerID]
		for key, m := range provider.Models {
			if m.ID == "" {
				m.ID = key
			}
			canonical := strings.ToLower(strings.TrimSpace(m.CanonicalModelID))
			if canonical == "" {
				if !vendors[providerID] {
					continue
				}
				canonical = providerID + "/" + strings.ToLower(m.ID)
			}
			vendor, _, ok := splitCanonicalID(canonical)
			if !ok {
				continue
			}
			existing, found := candidates[canonical]
			if !found || rank(providerID, vendor) < rank(existing.providerID, vendor) {
				candidates[canonical] = candidate{providerID: providerID, model: m}
			}
		}
	}

	entries := make([]models.ModelCatalogEntry, 0, len(candidates))
	for canonical, c := range candidates {
		vendor, modelID, _ := splitCanonicalID(canonical)
		m := c.model
		entry := models.ModelCatalogEntry{
			ID:          canonical,
			Vendor:      vendor,
			VendorName:  vendorDisplayName(vendor, providers),
			ModelID:     modelID,
			Description: m.Description,
			Status:      strings.TrimSpace(m.Status),
			LastUpdated: m.LastUpdated,
			SyncedAt:    syncedAt,
			ModelSpec: models.ModelSpec{
				DisplayName:      strings.TrimSpace(m.Name),
				Family:           m.Family,
				Reasoning:        m.Reasoning,
				ToolCall:         m.ToolCall,
				StructuredOutput: m.StructuredOutput,
				Attachment:       m.Attachment,
				OpenWeights:      m.OpenWeights,
				InputModalities:  normalizeList(m.Modalities.Input),
				OutputModalities: normalizeList(m.Modalities.Output),
				ContextWindow:    m.Limit.Context,
				MaxOutput:        m.Limit.Output,
				Knowledge:        m.Knowledge,
				ReleaseDate:      m.ReleaseDate,
			},
		}
		if m.Cost != nil {
			entry.InputPrice = m.Cost.Input
			entry.OutputPrice = m.Cost.Output
			entry.CacheReadPrice = m.Cost.CacheRead
			entry.CacheWritePrice = m.Cost.CacheWrite
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries, nil
}

func splitCanonicalID(id string) (vendor, modelID string, ok bool) {
	vendor, modelID, ok = strings.Cut(strings.TrimSpace(id), "/")
	if !ok || vendor == "" || modelID == "" {
		return "", "", false
	}
	return vendor, modelID, true
}

func vendorDisplayName(vendor string, providers map[string]devProvider) string {
	if name, ok := vendorNameOverrides[vendor]; ok {
		return name
	}
	if provider, ok := providers[vendor]; ok && strings.TrimSpace(provider.Name) != "" {
		return strings.TrimSpace(provider.Name)
	}
	words := strings.FieldsFunc(vendor, func(r rune) bool { return r == '-' || r == '_' })
	for i, word := range words {
		words[i] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}

func normalizeList(items []string) models.StringList {
	result := make(models.StringList, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		result = append(result, item)
	}
	return result
}
