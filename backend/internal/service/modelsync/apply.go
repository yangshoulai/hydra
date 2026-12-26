package modelsync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/service/convert"
)

const maxConfigWeight = 1000

// ErrChannelNotFound 渠道不存在
var ErrChannelNotFound = errors.New("channel not found")

// ApplyError 同步变更不合法（对应 HTTP 400），此时不会写入任何数据
type ApplyError struct {
	Message string
}

func (e *ApplyError) Error() string { return e.Message }

func applyError(format string, args ...any) error {
	return &ApplyError{Message: fmt.Sprintf(format, args...)}
}

// BreakerRemover 删除渠道模型配置后清理其熔断器（由 circuit.CircuitManager 实现）
type BreakerRemover interface {
	RemoveModelConfigBreaker(modelConfigID uint)
}

// SetBreakerRemover 设置熔断器清理器
func (s *SyncService) SetBreakerRemover(remover BreakerRemover) { s.breakerRemover = remover }

// ModelRegistrar 为渠道引用但尚不存在的统一模型建档，返回新建的模型名（由 admin.ModelService 实现）
type ModelRegistrar interface {
	EnsureModels(ctx context.Context, names []string) ([]string, error)
}

// SetModelRegistrar 设置统一模型建档器
func (s *SyncService) SetModelRegistrar(registrar ModelRegistrar) { s.modelRegistrar = registrar }

func validStatus(status string) bool { return status == "active" || status == "inactive" }

// ApplyRequest 应用同步请求
type ApplyRequest struct {
	// 添加的模型配置（model 为空则使用 channel_model）
	AddModels []AddItem `json:"add_models"`
	// 删除的模型配置ID列表
	DeleteModelIDs []uint `json:"delete_model_ids"`
	// 更新的模型配置
	UpdateModels []UpdateItem `json:"update_models"`
	// 为尚不存在的统一模型自动建档（优先使用模型库元数据），否则这些模型不会出现在 /v1/models
	CreateMissingModels bool `json:"create_missing_models"`
}

// AddItem 新增的模型配置
type AddItem struct {
	Model         string            `json:"model"`
	ChannelModel  string            `json:"channel_model" binding:"required"`
	Weight        int               `json:"weight"`
	Priority      int               `json:"priority"`
	ProtocolMap   map[string]string `json:"protocol_map"`
	EndpointTypes []string          `json:"endpoint_types"`
	TestPrompt    string            `json:"test_prompt"`
	Status        string            `json:"status"` // 为空时启用
	Remark        string            `json:"remark"`
}

// UpdateItem 更新的模型配置；未提供的字段保持原值
type UpdateItem struct {
	ID            uint               `json:"id" binding:"required"`
	Model         string             `json:"model"`
	ChannelModel  string             `json:"channel_model" binding:"required"`
	Weight        int                `json:"weight"`
	Priority      *int               `json:"priority"`
	ProtocolMap   *map[string]string `json:"protocol_map"`
	EndpointTypes []string           `json:"endpoint_types"`
	TestPrompt    *string            `json:"test_prompt"`
	Status        string             `json:"status"` // 为空时保持原值
	Remark        *string            `json:"remark"`
}

// ApplyResult 应用同步结果
type ApplyResult struct {
	Success      bool   `json:"success"`
	Message      string `json:"message"`
	AddedCount   int    `json:"added_count"`
	UpdatedCount int    `json:"updated_count"`
	DeletedCount int    `json:"deleted_count"`
	// CreatedModels 自动创建的统一模型
	CreatedModels []string `json:"created_models"`
}

// ApplyChanges 批量应用渠道模型变更。
//
// 先整体校验（配置归属、端点类型、权重、变更后上游模型名不重复），校验失败返回 *ApplyError 且不写入；
// 校验通过后在单个事务内按「删除 → 更新 → 新增」写入，任一步失败整体回滚。
func (s *SyncService) ApplyChanges(ctx context.Context, channelID uint, req ApplyRequest) (*ApplyResult, error) {
	channel, err := s.channelRepo.FindByID(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("查询渠道失败: %w", err)
	}
	if channel == nil {
		return nil, ErrChannelNotFound
	}
	existing, err := s.modelConfigRepo.FindByChannelID(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("查询渠道模型配置失败: %w", err)
	}
	byID := make(map[uint]*models.ChannelModelConfig, len(existing))
	for _, config := range existing {
		byID[config.ID] = config
	}

	// 删除：去重并校验配置属于该渠道
	deleteIDs := make([]uint, 0, len(req.DeleteModelIDs))
	deleting := make(map[uint]bool, len(req.DeleteModelIDs))
	for _, id := range req.DeleteModelIDs {
		if deleting[id] {
			continue
		}
		if byID[id] == nil {
			return nil, applyError("要删除的模型配置 %d 不存在或不属于该渠道", id)
		}
		deleting[id] = true
		deleteIDs = append(deleteIDs, id)
	}

	// 更新：校验归属，在副本上修改，校验通过前不影响原数据
	updates := make([]*models.ChannelModelConfig, 0, len(req.UpdateModels))
	updating := make(map[uint]bool, len(req.UpdateModels))
	renamed := make(map[uint]bool)
	for _, item := range req.UpdateModels {
		current := byID[item.ID]
		if current == nil {
			return nil, applyError("要更新的模型配置 %d 不存在或不属于该渠道", item.ID)
		}
		if deleting[item.ID] || updating[item.ID] {
			return nil, applyError("模型配置 %d 在本次变更中重复出现", item.ID)
		}
		updating[item.ID] = true

		channelModel := strings.TrimSpace(item.ChannelModel)
		if err := validateItem(channelModel, item.Weight, item.EndpointTypes); err != nil {
			return nil, err
		}
		config := *current
		config.Model = firstNonEmpty(item.Model, channelModel)
		if config.ChannelModel != channelModel {
			renamed[config.ID] = true
		}
		config.ChannelModel = channelModel
		if item.Weight > 0 {
			config.Weight = item.Weight
		}
		if item.Priority != nil {
			if *item.Priority < -100 || *item.Priority > 100 {
				return nil, applyError("优先级必须在 -100 到 100 之间")
			}
			config.Priority = *item.Priority
		}
		if item.Remark != nil {
			config.Remark = *item.Remark
		}
		if item.Status != "" {
			if !validStatus(item.Status) {
				return nil, applyError("模型 %s 的状态无效", channelModel)
			}
			config.Status = item.Status
		}
		if len(item.EndpointTypes) > 0 {
			config.EndpointTypes = models.EndpointTypes(item.EndpointTypes)
		}
		if item.TestPrompt != nil {
			config.TestPrompt = *item.TestPrompt
		}
		if item.ProtocolMap != nil {
			config.ProtocolMap = *item.ProtocolMap
		}
		protocolMap, err := convert.SanitizeProtocolMap(config.ProtocolMap, config.EndpointTypes)
		if err != nil {
			return nil, applyError("%s", err.Error())
		}
		config.ProtocolMap = protocolMap
		updates = append(updates, &config)
	}

	// 新增
	adds := make([]*models.ChannelModelConfig, 0, len(req.AddModels))
	for _, item := range req.AddModels {
		channelModel := strings.TrimSpace(item.ChannelModel)
		if err := validateItem(channelModel, item.Weight, item.EndpointTypes); err != nil {
			return nil, err
		}
		endpointTypes := item.EndpointTypes
		if len(endpointTypes) == 0 {
			endpointTypes = []string{endpoint.TypeOpenAIChatCompletions}
		}
		status := firstNonEmpty(item.Status, "active")
		if !validStatus(status) {
			return nil, applyError("模型 %s 的状态无效", channelModel)
		}
		weight := item.Weight
		if weight <= 0 {
			weight = channel.Weight
		}
		if item.Priority < -100 || item.Priority > 100 {
			return nil, applyError("优先级必须在 -100 到 100 之间")
		}
		protocolMap, err := convert.SanitizeProtocolMap(item.ProtocolMap, endpointTypes)
		if err != nil {
			return nil, applyError("%s", err.Error())
		}
		adds = append(adds, &models.ChannelModelConfig{
			ChannelID:     channelID,
			Model:         firstNonEmpty(item.Model, channelModel),
			ChannelModel:  channelModel,
			Weight:        weight,
			Priority:      item.Priority,
			ProtocolMap:   protocolMap,
			EndpointTypes: models.EndpointTypes(endpointTypes),
			TestPrompt:    item.TestPrompt,
			Status:        status,
			Remark:        item.Remark,
		})
	}

	// 变更后同一渠道内的上游模型名必须唯一（与数据库唯一约束一致，提前给出可读的错误）
	finalNames := make(map[string]bool, len(existing)+len(adds))
	for _, config := range existing {
		if !deleting[config.ID] && !updating[config.ID] {
			finalNames[config.ChannelModel] = true
		}
	}
	for _, config := range append(append([]*models.ChannelModelConfig{}, updates...), adds...) {
		if finalNames[config.ChannelModel] {
			return nil, applyError("上游模型 %s 在该渠道中重复配置", config.ChannelModel)
		}
		finalNames[config.ChannelModel] = true
	}

	if err := s.modelConfigRepo.ApplyChannelChanges(ctx, deleteIDs, updates, adds); err != nil {
		return nil, fmt.Errorf("保存渠道模型配置失败（已全部回滚）: %w", err)
	}

	created := []string{}
	if req.CreateMissingModels && s.modelRegistrar != nil {
		names := make([]string, 0, len(updates)+len(adds))
		for _, config := range append(append([]*models.ChannelModelConfig{}, updates...), adds...) {
			names = append(names, config.Model)
		}
		// 建档失败不影响已保存的渠道配置，可稍后在模型管理中补建
		if created, err = s.modelRegistrar.EnsureModels(ctx, names); err != nil {
			s.logger.Warn("自动创建统一模型失败", slog.Uint64("channel_id", uint64(channelID)), slog.String("error", err.Error()))
		}
	}

	// 已删除或改为其他上游模型的配置，旧熔断状态不再适用
	if s.breakerRemover != nil {
		for _, id := range deleteIDs {
			s.breakerRemover.RemoveModelConfigBreaker(id)
		}
		for id := range renamed {
			s.breakerRemover.RemoveModelConfigBreaker(id)
		}
	}

	s.logger.Info("渠道模型同步已应用",
		slog.Uint64("channel_id", uint64(channelID)),
		slog.String("channel_name", channel.Name),
		slog.Int("added", len(adds)),
		slog.Int("updated", len(updates)),
		slog.Int("deleted", len(deleteIDs)),
	)
	return &ApplyResult{
		Success:       true,
		Message:       "渠道模型已保存",
		AddedCount:    len(adds),
		UpdatedCount:  len(updates),
		DeletedCount:  len(deleteIDs),
		CreatedModels: created,
	}, nil
}

func validateItem(channelModel string, weight int, endpointTypes []string) error {
	if channelModel == "" {
		return applyError("上游模型名不能为空")
	}
	if len(channelModel) > 100 {
		return applyError("上游模型名 %s 超过 100 个字符", channelModel)
	}
	if weight < 0 || weight > maxConfigWeight {
		return applyError("模型 %s 的权重必须在 1-%d 之间", channelModel, maxConfigWeight)
	}
	for _, endpointType := range endpointTypes {
		if _, err := endpoint.Get(endpointType); err != nil {
			return applyError("模型 %s 的端点类型 %s 不受支持", channelModel, endpointType)
		}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}
