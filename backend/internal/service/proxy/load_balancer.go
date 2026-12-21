package proxy

import (
	"context"
	"log/slog"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"github.com/yangshoulai/hydra/internal/service/circuit"
	"github.com/yangshoulai/hydra/internal/service/convert"
)

// RouteResult 路由结果
type RouteResult struct {
	Channel       *models.Channel    // 选定的渠道
	Key           *models.ChannelKey // 选定的 Key
	ModelConfigID uint               // 选中的模型配置ID
	ChannelModel  string             // 渠道模型名
	Model         string             // 统一模型名
	ModelWeight   int                // 模型配置权重
	KeyGroups     []string           // 模型配置对应的密钥分组
	// UpstreamEndpointType 上游实际协议；与客户端端点不同时需要协议转换，空表示同协议
	UpstreamEndpointType string

	KeyProbeAcquired         bool // 是否领取了 Key half-open 探测名额
	ModelConfigProbeAcquired bool // 是否领取了模型配置 half-open 探测名额
}

type channelRouteCandidate struct {
	channel *models.Channel
	configs []models.ChannelModelConfig
	keys    []models.ChannelKey
}

type modelRouteCandidate struct {
	channel *models.Channel
	config  models.ChannelModelConfig
	keys    []models.ChannelKey
	weight  int64
}

// LoadBalancer 负载均衡器,协调多渠道流量分配
type LoadBalancer struct {
	channelSelector *ChannelSelector
	keySelector     *KeySelector
	modelRouter     *ModelRouter
	circuitManager  *circuit.CircuitManager
}

// NewLoadBalancer 创建负载均衡器
func NewLoadBalancer(
	logger *slog.Logger,
	channelRepo *repository.ChannelRepository,
	circuitManager *circuit.CircuitManager,
	_ string,
) *LoadBalancer {
	keySelector := NewKeySelector()
	channelSelector := NewChannelSelector(channelRepo, circuitManager)
	modelRouter := NewModelRouter(logger)

	loadBalancer := &LoadBalancer{
		channelSelector: channelSelector,
		keySelector:     keySelector,
		modelRouter:     modelRouter,
		circuitManager:  circuitManager,
	}
	return loadBalancer
}

// Route 为请求路由到合适的 Channel 和 Key
// 通过 ProxyContext 读取模型、端点类型、TraceID 以及已失败的排除集合。
func (lb *LoadBalancer) Route(ctx context.Context, proxyCtx *ProxyContext) (*RouteResult, error) {
	excludeMap := make(map[uint]bool)
	for _, channelID := range proxyCtx.FailedChannelIDs {
		excludeMap[channelID] = true
	}
	excludeModelMap := make(map[uint]bool)
	for _, modelID := range proxyCtx.FailedModelIDs {
		excludeModelMap[modelID] = true
	}
	excludeKeyMap := make(map[uint]bool)
	for _, keyID := range proxyCtx.FailedKeyIDs {
		excludeKeyMap[keyID] = true
	}
	result, err := lb.routeWithExclusions(
		ctx,
		proxyCtx.Model,
		proxyCtx.Endpoint.GetType(),
		proxyCtx.IsStreamRequest,
		excludeMap,
		excludeModelMap,
		excludeKeyMap,
		proxyCtx.TraceID,
		affinityForContext(proxyCtx),
	)
	if err != nil {
		return nil, err
	}

	return result, nil
}

func (lb *LoadBalancer) routeWithExclusions(
	ctx context.Context,
	model string,
	endpointType string,
	isStream bool,
	excludeChannels map[uint]bool,
	excludeModelConfigs map[uint]bool,
	excludeKeys map[uint]bool,
	traceID string,
	preference ...*routeAffinity,
) (*RouteResult, error) {
	for guard := 0; guard < 32; guard++ {
		channels, err := lb.channelSelector.SelectChannels(ctx, model, endpointType, isStream, excludeChannels)
		if err != nil {
			return nil, err
		}

		candidates := make([]*channelRouteCandidate, 0, len(channels))
		for i := range channels {
			routeCandidate, ok := buildChannelRouteCandidate(&channels[i], excludeModelConfigs, excludeKeys)
			if ok {
				candidates = append(candidates, routeCandidate)
			}
		}

		if len(candidates) == 0 {
			return nil, ErrNoAvailableRoute
		}

		modelCandidates := buildModelRouteCandidates(candidates)
		if len(modelCandidates) == 0 {
			return nil, ErrNoAvailableRoute
		}

		var preferred *routeAffinity
		if len(preference) > 0 {
			preferred = preference[0]
		}
		// 严格会话（如 previous_response_id）必须回到原路由，可跨优先级层；
		// 非严格的会话偏好只在当前最高优先级层内生效，主渠道恢复后流量会回到主渠道。
		topTier := topPriorityCandidates(modelCandidates)
		preferredPool := topTier
		if preferred != nil && preferred.Strict {
			preferredPool = modelCandidates
		}
		selectedCandidate := preferredCandidate(preferredPool, preferred)
		if selectedCandidate == nil {
			if preferred != nil && preferred.Strict && preferred.ChannelID > 0 {
				return nil, ErrSessionRouteUnavailable
			}
			selectedCandidate = lb.modelRouter.RouteModel(topTier, traceID)
		}
		if selectedCandidate == nil {
			return nil, ErrNoAvailableRoute
		}

		routeResult, ok := lb.selectRouteFromModelCandidate(selectedCandidate)
		if !ok {
			return nil, ErrNoAvailableRoute
		}
		routeResult.UpstreamEndpointType = upstreamEndpointType(selectedCandidate.config, endpointType)
		if preferred != nil && preferred.ChannelID == routeResult.Channel.ID {
			for _, key := range selectedCandidate.keys {
				if key.ID == preferred.KeyID {
					copied := key
					routeResult.Key = &copied
					break
				}
			}
			if preferred.Strict && preferred.KeyID > 0 && routeResult.Key.ID != preferred.KeyID {
				return nil, ErrSessionRouteUnavailable
			}
		}
		probeReserved, keyUnavailable, modelConfigUnavailable := lb.tryReserveRouteProbe(routeResult)
		if probeReserved {
			return routeResult, nil
		}

		// 候选在路由与领取 half-open 探测名额之间被其它并发请求抢占，
		// 本请求排除该最小路由单元后重新选择。
		if keyUnavailable && routeResult.Key != nil {
			excludeKeys[routeResult.Key.ID] = true
		}
		if modelConfigUnavailable && routeResult.ModelConfigID != 0 {
			excludeModelConfigs[routeResult.ModelConfigID] = true
		}
	}
	return nil, ErrNoAvailableRoute
}

func modelConfigWeight(config models.ChannelModelConfig) int {
	return int(modelConfigRouteWeight(config))
}

func modelConfigRouteWeight(config models.ChannelModelConfig) int64 {
	return normalizedWeight(config.Weight)
}

func buildChannelRouteCandidate(
	channel *models.Channel,
	excludeModelConfigs map[uint]bool,
	excludeKeys map[uint]bool,
) (*channelRouteCandidate, bool) {
	candidateConfigs := filterModelConfigs(channel.ModelConfigs, excludeModelConfigs)
	if len(candidateConfigs) == 0 {
		return nil, false
	}

	candidateKeys := filterKeys(channel.ChannelKeys, excludeKeys)
	if len(candidateKeys) == 0 {
		return nil, false
	}

	candidateConfigs = filterConfigsWithAvailableKeys(candidateConfigs, candidateKeys)
	if len(candidateConfigs) == 0 {
		return nil, false
	}

	return &channelRouteCandidate{
		channel: channel,
		configs: candidateConfigs,
		keys:    candidateKeys,
	}, true
}

func buildModelRouteCandidates(channelCandidates []*channelRouteCandidate) []*modelRouteCandidate {
	modelCandidates := make([]*modelRouteCandidate, 0)
	for _, candidate := range channelCandidates {
		if candidate == nil || candidate.channel == nil {
			continue
		}
		for _, config := range candidate.configs {
			selectedKeys := filterKeysByConfig(candidate.keys, config)
			if len(selectedKeys) == 0 {
				continue
			}
			modelCandidates = append(modelCandidates, &modelRouteCandidate{
				channel: candidate.channel,
				config:  config,
				keys:    selectedKeys,
				weight:  modelConfigRouteWeight(config),
			})
		}
	}
	return modelCandidates
}

func (lb *LoadBalancer) selectRouteFromModelCandidate(
	candidate *modelRouteCandidate,
) (*RouteResult, bool) {
	if candidate == nil || candidate.channel == nil || len(candidate.keys) == 0 {
		return nil, false
	}

	selectedConfig := candidate.config
	selectedKey := lb.keySelector.SelectKey(candidate.channel, candidate.keys)

	result := &RouteResult{
		Channel:       candidate.channel,
		Key:           &selectedKey,
		ModelConfigID: selectedConfig.ID,
		ChannelModel:  selectedConfig.ChannelModel,
		Model:         selectedConfig.Model,
		ModelWeight:   modelConfigWeight(selectedConfig),
		KeyGroups:     selectedConfig.KeyGroups,
	}
	return result, true
}

func (lb *LoadBalancer) tryReserveRouteProbe(routeResult *RouteResult) (ok bool, keyUnavailable bool, modelConfigUnavailable bool) {
	if lb.circuitManager == nil || routeResult == nil || routeResult.Key == nil {
		return true, false, false
	}

	keyOK, keyAcquired := lb.circuitManager.TryAcquireKeyProbe(routeResult.Key.ID)
	if !keyOK {
		return false, true, false
	}

	modelOK, modelAcquired := true, false
	if routeResult.ModelConfigID != 0 {
		modelOK, modelAcquired = lb.circuitManager.TryAcquireModelConfigProbe(routeResult.ModelConfigID, routeResult.Channel.ID)
	}
	if !modelOK {
		if keyAcquired {
			lb.circuitManager.ReleaseKeyProbe(routeResult.Key.ID)
		}
		return false, false, true
	}

	routeResult.KeyProbeAcquired = keyAcquired
	routeResult.ModelConfigProbeAcquired = modelAcquired
	return true, false, false
}

func filterModelConfigs(configs []models.ChannelModelConfig, exclude map[uint]bool) []models.ChannelModelConfig {
	if len(exclude) == 0 {
		return configs
	}
	result := make([]models.ChannelModelConfig, 0, len(configs))
	for _, config := range configs {
		if !exclude[config.ID] {
			result = append(result, config)
		}
	}
	return result
}

func filterKeys(keys []models.ChannelKey, exclude map[uint]bool) []models.ChannelKey {
	if len(exclude) == 0 {
		return keys
	}
	result := make([]models.ChannelKey, 0, len(keys))
	for _, key := range keys {
		if !exclude[key.ID] {
			result = append(result, key)
		}
	}
	return result
}

func collectKeyGroups(configs []models.ChannelModelConfig) map[string]struct{} {
	groups := make(map[string]struct{})
	for _, config := range configs {
		for _, group := range config.KeyGroups {
			groups[group] = struct{}{}
		}
	}
	return groups
}

func collectKeyGroupsFromConfig(config models.ChannelModelConfig) map[string]struct{} {
	groups := make(map[string]struct{}, len(config.KeyGroups))
	for _, group := range config.KeyGroups {
		groups[group] = struct{}{}
	}
	return groups
}

func collectKeyGroupsFromKeys(keys []models.ChannelKey) map[string]struct{} {
	groups := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		groups[key.ChannelKeyGroup] = struct{}{}
	}
	return groups
}

func filterConfigsWithAvailableKeys(configs []models.ChannelModelConfig, keys []models.ChannelKey) []models.ChannelModelConfig {
	availableGroups := collectKeyGroupsFromKeys(keys)
	result := make([]models.ChannelModelConfig, 0, len(configs))
	for _, config := range configs {
		for _, group := range config.KeyGroups {
			if _, ok := availableGroups[group]; ok {
				result = append(result, config)
				break
			}
		}
	}
	return result
}

func filterKeysByGroup(keys []models.ChannelKey, groups map[string]struct{}) []models.ChannelKey {
	if len(groups) == 0 {
		return nil
	}
	result := make([]models.ChannelKey, 0, len(keys))
	for _, key := range keys {
		if _, ok := groups[key.ChannelKeyGroup]; ok {
			result = append(result, key)
		}
	}
	return result
}

func filterKeysByConfig(keys []models.ChannelKey, config models.ChannelModelConfig) []models.ChannelKey {
	return filterKeysByGroup(keys, collectKeyGroupsFromConfig(config))
}

func affinityForContext(pc *ProxyContext) *routeAffinity {
	if pc.RequiredRoute != nil {
		return pc.RequiredRoute
	}
	return pc.PreferredRoute
}
func preferredCandidate(candidates []*modelRouteCandidate, preferred *routeAffinity) *modelRouteCandidate {
	if preferred == nil || preferred.ChannelID == 0 {
		return nil
	}
	var sameChannel *modelRouteCandidate
	for _, candidate := range candidates {
		if candidate.channel.ID != preferred.ChannelID {
			continue
		}
		if sameChannel == nil {
			sameChannel = candidate
		}
		for _, key := range candidate.keys {
			if key.ID == preferred.KeyID {
				return candidate
			}
		}
	}
	if preferred.Strict && preferred.KeyID > 0 {
		return nil
	}
	return sameChannel
}

// topPriorityCandidates 返回优先级最高的一层候选（输入为空时返回空）。
func topPriorityCandidates(candidates []*modelRouteCandidate) []*modelRouteCandidate {
	if len(candidates) == 0 {
		return candidates
	}
	top := candidates[0].config.Priority
	uniform := true
	for _, candidate := range candidates[1:] {
		if candidate.config.Priority != top {
			uniform = false
			if candidate.config.Priority > top {
				top = candidate.config.Priority
			}
		}
	}
	if uniform {
		return candidates
	}
	result := make([]*modelRouteCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.config.Priority == top {
			result = append(result, candidate)
		}
	}
	return result
}

// upstreamEndpointType 返回模型配置为该客户端协议声明的上游协议（仅限支持的转换组合）
func upstreamEndpointType(config models.ChannelModelConfig, clientType string) string {
	upstream := config.ProtocolMap[clientType]
	if upstream == "" || upstream == clientType || !convert.IsSupported(clientType, upstream) {
		return ""
	}
	return upstream
}

// converterFor 返回本次路由需要使用的协议转换器
func (r *RouteResult) converterFor(clientType string) (convert.Converter, bool) {
	if r == nil || r.UpstreamEndpointType == "" {
		return nil, false
	}
	return convert.Get(clientType, r.UpstreamEndpointType)
}

// upstreamProtocol 上游响应实际使用的协议（用于用量解析）
func (r *RouteResult) upstreamProtocol(clientType string) string {
	if r != nil && r.UpstreamEndpointType != "" {
		return r.UpstreamEndpointType
	}
	return clientType
}
