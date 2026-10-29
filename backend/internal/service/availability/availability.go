// Package availability 计算网关当前实际可提供的统一模型。
//
// 「可提供」与代理路由的判定保持一致：结构上可路由（见 ModelRepository.ListServableRoutes），
// 且对应的渠道模型配置与密钥都未处于熔断状态。仅存在于模型管理、但没有可用渠道或密钥的模型不会被列出。
package availability

import (
	"context"
	"sort"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
)

// BreakerChecker 熔断状态查询（由 circuit.CircuitManager 实现）
type BreakerChecker interface {
	IsModelConfigAvailable(modelConfigID uint) bool
	IsKeyAvailable(keyID uint) bool
}

// Service 模型可用性服务
type Service struct {
	modelRepo *repository.ModelRepository
	breakers  BreakerChecker
}

// NewService 创建模型可用性服务；breakers 为 nil 时只做结构判定
func NewService(modelRepo *repository.ModelRepository, breakers BreakerChecker) *Service {
	return &Service{modelRepo: modelRepo, breakers: breakers}
}

// AvailableNames 返回当前可提供的统一模型名集合；endpointType 为空表示任意端点
func (s *Service) AvailableNames(ctx context.Context, endpointType string) (map[string]bool, error) {
	routes, err := s.modelRepo.ListServableRoutes(ctx, endpointType)
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool)
	for _, route := range routes {
		if names[route.Model] {
			continue
		}
		if s.breakers != nil && (!s.breakers.IsModelConfigAvailable(route.ConfigID) || !s.breakers.IsKeyAvailable(route.KeyID)) {
			continue
		}
		names[route.Model] = true
	}
	return names, nil
}

// AvailableModels 返回当前可提供的统一模型（按名称排序）
func (s *Service) AvailableModels(ctx context.Context, endpointType string) ([]models.Model, error) {
	names, err := s.AvailableNames(ctx, endpointType)
	if err != nil {
		return nil, err
	}
	list := make([]string, 0, len(names))
	for name := range names {
		list = append(list, name)
	}
	sort.Strings(list)
	return s.modelRepo.ListByNames(ctx, list)
}
