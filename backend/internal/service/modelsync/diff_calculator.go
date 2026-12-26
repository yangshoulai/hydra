package modelsync

import (
	"sort"

	"github.com/yangshoulai/hydra/internal/models"
)

// ModelDiffType 模型差异类型
type ModelDiffType string

const (
	DiffTypeAdded    ModelDiffType = "added"    // 新增模型（上游有，本地没有）
	DiffTypeRemoved  ModelDiffType = "removed"  // 移除模型（本地有，上游没有）
	DiffTypeExisting ModelDiffType = "existing" // 存量模型（两边都有）
)

// ModelDiff 模型差异项
type ModelDiff struct {
	Type           ModelDiffType              `json:"type"`
	Model          string                     `json:"model"`
	ChannelModel   string                     `json:"channel_model"`
	ExistingConfig *models.ChannelModelConfig `json:"existing_config,omitempty"` // 对于存量模型，包含现有配置
}

// SyncDiff 同步差异汇总
type SyncDiff struct {
	TotalUpstreamModels int         `json:"total_upstream_models"` // 上游模型总数
	TotalLocalModels    int         `json:"total_local_models"`    // 本地配置模型总数
	AddedCount          int         `json:"added_count"`           // 新增模型数
	RemovedCount        int         `json:"removed_count"`         // 移除模型数
	ExistingCount       int         `json:"existing_count"`        // 存量模型数
	Diffs               []ModelDiff `json:"diffs"`                 // 差异详情
}

// calculateDiff 计算上游模型和本地配置的差异，按 新增 → 存量 → 移除 排序，同类型按模型名排序
func calculateDiff(upstreamModels []string, localConfigs []*models.ChannelModelConfig) *SyncDiff {
	local := make(map[string]*models.ChannelModelConfig, len(localConfigs))
	for _, config := range localConfigs {
		local[config.ChannelModel] = config
	}
	diff := &SyncDiff{
		TotalUpstreamModels: len(upstreamModels),
		TotalLocalModels:    len(localConfigs),
		Diffs:               make([]ModelDiff, 0, len(upstreamModels)),
	}
	upstream := make(map[string]bool, len(upstreamModels))
	for _, name := range upstreamModels {
		upstream[name] = true
		if config := local[name]; config != nil {
			diff.Diffs = append(diff.Diffs, ModelDiff{Type: DiffTypeExisting, Model: config.Model, ChannelModel: name, ExistingConfig: config})
			diff.ExistingCount++
			continue
		}
		diff.Diffs = append(diff.Diffs, ModelDiff{Type: DiffTypeAdded, ChannelModel: name})
		diff.AddedCount++
	}
	for _, config := range localConfigs {
		if !upstream[config.ChannelModel] {
			diff.Diffs = append(diff.Diffs, ModelDiff{Type: DiffTypeRemoved, Model: config.Model, ChannelModel: config.ChannelModel, ExistingConfig: config})
			diff.RemovedCount++
		}
	}
	order := map[ModelDiffType]int{DiffTypeAdded: 0, DiffTypeExisting: 1, DiffTypeRemoved: 2}
	sort.SliceStable(diff.Diffs, func(i, j int) bool {
		if left, right := order[diff.Diffs[i].Type], order[diff.Diffs[j].Type]; left != right {
			return left < right
		}
		return diff.Diffs[i].ChannelModel < diff.Diffs[j].ChannelModel
	})
	return diff
}
