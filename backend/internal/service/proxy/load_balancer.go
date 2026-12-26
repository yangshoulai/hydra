package proxy

import (
	"context"
	"sort"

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
	// UpstreamEndpointType 上游实际协议；与客户端端点不同时需要协议转换，空表示同协议
	UpstreamEndpointType string
	Trace                *models.RouteTrace // 选路依据，写入请求日志

	KeyProbeAcquired         bool // 是否领取了 Key half-open 探测名额
	ModelConfigProbeAcquired bool // 是否领取了模型配置 half-open 探测名额
}

// modelRouteCandidate 一条可用的「渠道 + 模型配置」及其可用密钥
type modelRouteCandidate struct {
	channel *models.Channel
	config  models.ChannelModelConfig
	keys    []models.ChannelKey
	weight  int64
}

// routeExclusions 本次请求内不再参与选路的单元
type routeExclusions struct {
	channels  map[uint]bool
	configs   map[uint]bool
	keys      map[uint]bool
	probeBusy map[uint]bool // 因半开探测名额被占用而排除的模型配置，仅用于展示
}

func newRouteExclusions(proxyCtx *ProxyContext) *routeExclusions {
	toSet := func(ids []uint) map[uint]bool {
		set := make(map[uint]bool, len(ids))
		for _, id := range ids {
			set[id] = true
		}
		return set
	}
	return &routeExclusions{
		channels:  toSet(proxyCtx.FailedChannelIDs),
		configs:   toSet(proxyCtx.FailedModelIDs),
		keys:      toSet(proxyCtx.FailedKeyIDs),
		probeBusy: map[uint]bool{},
	}
}

// LoadBalancer 负载均衡器：过滤可用候选 → 取最高优先级层 → 会话粘滞或加权随机 → 轮询密钥
type LoadBalancer struct {
	channelRepo    *repository.ChannelRepository
	keySelector    *KeySelector
	circuitManager *circuit.CircuitManager
}

// NewLoadBalancer 创建负载均衡器
func NewLoadBalancer(channelRepo *repository.ChannelRepository, circuitManager *circuit.CircuitManager) *LoadBalancer {
	return &LoadBalancer{channelRepo: channelRepo, keySelector: NewKeySelector(), circuitManager: circuitManager}
}

// Route 为请求选择渠道、模型配置与密钥。
// 失败时把候选及其不可用原因写入 proxyCtx.RouteFailure，供请求日志展示。
func (lb *LoadBalancer) Route(ctx context.Context, proxyCtx *ProxyContext) (*RouteResult, error) {
	endpointType := proxyCtx.Endpoint.GetType()
	channels, err := lb.channelRepo.FindByModel(ctx, proxyCtx.Model, endpointType, proxyCtx.IsStreamRequest)
	if err != nil {
		return nil, err
	}

	excluded := newRouteExclusions(proxyCtx)
	affinity := affinityForContext(proxyCtx)
	for guard := 0; guard < 32; guard++ {
		candidates, trace := lb.collectCandidates(channels, excluded)
		result, routeErr := lb.pick(candidates, affinity, trace)
		if routeErr != nil {
			trace.sortAndTrim()
			proxyCtx.RouteFailure = trace.RouteTrace
			return nil, routeErr
		}
		result.UpstreamEndpointType = upstreamEndpointType(configByID(candidates, result.ModelConfigID), endpointType)

		reserved, keyBusy, configBusy := lb.tryReserveRouteProbe(result)
		if reserved {
			trace.Probe = result.KeyProbeAcquired || result.ModelConfigProbeAcquired
			trace.markStates(result.ModelConfigID)
			result.Trace = trace.RouteTrace
			return result, nil
		}
		// 候选在选路与领取 half-open 探测名额之间被并发请求抢占，排除后重新选择
		if keyBusy {
			excluded.keys[result.Key.ID] = true
		}
		if configBusy {
			excluded.configs[result.ModelConfigID] = true
			excluded.probeBusy[result.ModelConfigID] = true
		}
	}
	return nil, ErrNoAvailableRoute
}

// collectCandidates 过滤出可用候选，并记录每条配置的状态。
// 渠道内任意启用的密钥都可以服务该渠道的全部模型。
func (lb *LoadBalancer) collectCandidates(channels []models.Channel, excluded *routeExclusions) ([]*modelRouteCandidate, *routeTraceBuilder) {
	candidates := make([]*modelRouteCandidate, 0, len(channels))
	trace := newRouteTraceBuilder()
	for i := range channels {
		channel := &channels[i]
		keys := make([]models.ChannelKey, 0, len(channel.ChannelKeys))
		for _, key := range channel.ChannelKeys {
			if !excluded.keys[key.ID] && lb.isKeyAvailable(key.ID) {
				keys = append(keys, key)
			}
		}
		for _, config := range channel.ModelConfigs {
			state := models.RouteStateAvailable
			switch {
			case excluded.probeBusy[config.ID]:
				state = models.RouteStateProbeBusy
			case excluded.channels[channel.ID] || excluded.configs[config.ID]:
				state = models.RouteStateFailed
			case !lb.isModelConfigAvailable(config.ID):
				state = models.RouteStateCircuitOpen
			case len(keys) == 0:
				state = models.RouteStateKeyUnavailable
			}
			trace.add(channel, config, len(keys), state)
			if state != models.RouteStateAvailable {
				continue
			}
			candidates = append(candidates, &modelRouteCandidate{
				channel: channel, config: config, keys: keys, weight: normalizedWeight(config.Weight),
			})
		}
	}
	return candidates, trace
}

// pick 在候选中选择一条路由。
// 严格会话（previous_response_id）必须回到原路由，可跨优先级层；
// 普通会话粘滞只在当前最高优先级层内生效，主渠道恢复后流量会回到主渠道。
func (lb *LoadBalancer) pick(candidates []*modelRouteCandidate, preferred *routeAffinity, trace *routeTraceBuilder) (*RouteResult, error) {
	if len(candidates) == 0 {
		if preferred != nil && preferred.Strict && preferred.ChannelID > 0 {
			return nil, ErrSessionRouteUnavailable
		}
		return nil, ErrNoAvailableRoute
	}
	topTier := topPriorityCandidates(candidates)
	pool := topTier
	strict := preferred != nil && preferred.Strict
	if strict {
		pool = candidates
	}
	selected := preferredCandidate(pool, preferred)
	switch {
	case selected != nil && strict:
		trace.Reason = models.RouteReasonSessionStrict
	case selected != nil:
		trace.Reason = models.RouteReasonSession
	case strict && preferred.ChannelID > 0:
		return nil, ErrSessionRouteUnavailable
	case len(topTier) == 1:
		selected = topTier[0]
		trace.Reason = models.RouteReasonSingle
	default:
		weights := make([]int64, len(topTier))
		for i, candidate := range topTier {
			weights[i] = candidate.weight
		}
		selected = topTier[weightedRandomIndex(weights)]
		trace.Reason = models.RouteReasonWeighted
	}

	key := lb.keySelector.SelectKey(selected.channel, selected.keys)
	if preferred != nil && preferred.ChannelID == selected.channel.ID {
		for _, candidateKey := range selected.keys {
			if candidateKey.ID == preferred.KeyID {
				key = candidateKey
				break
			}
		}
		if strict && preferred.KeyID > 0 && key.ID != preferred.KeyID {
			return nil, ErrSessionRouteUnavailable
		}
	}
	return &RouteResult{
		Channel:       selected.channel,
		Key:           &key,
		ModelConfigID: selected.config.ID,
		ChannelModel:  selected.config.ChannelModel,
		Model:         selected.config.Model,
		ModelWeight:   int(selected.weight),
	}, nil
}

func (lb *LoadBalancer) isKeyAvailable(keyID uint) bool {
	return lb.circuitManager == nil || lb.circuitManager.IsKeyAvailable(keyID)
}

func (lb *LoadBalancer) isModelConfigAvailable(configID uint) bool {
	return lb.circuitManager == nil || lb.circuitManager.IsModelConfigAvailable(configID)
}

func (lb *LoadBalancer) tryReserveRouteProbe(routeResult *RouteResult) (ok bool, keyUnavailable bool, modelConfigUnavailable bool) {
	if lb.circuitManager == nil || routeResult == nil || routeResult.Key == nil {
		return true, false, false
	}

	keyOK, keyAcquired := lb.circuitManager.TryAcquireKeyProbe(routeResult.Key.ID)
	if !keyOK {
		return false, true, false
	}

	modelOK, modelAcquired := lb.circuitManager.TryAcquireModelConfigProbe(routeResult.ModelConfigID, routeResult.Channel.ID)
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

func configByID(candidates []*modelRouteCandidate, id uint) models.ChannelModelConfig {
	for _, candidate := range candidates {
		if candidate.config.ID == id {
			return candidate.config
		}
	}
	return models.ChannelModelConfig{}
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
	for _, candidate := range candidates[1:] {
		top = max(top, candidate.config.Priority)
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

// routeTraceBuilder 收集候选状态，按优先级、权重排序后截断
type routeTraceBuilder struct {
	*models.RouteTrace
}

func newRouteTraceBuilder() *routeTraceBuilder {
	return &routeTraceBuilder{RouteTrace: &models.RouteTrace{Candidates: []models.RouteCandidate{}}}
}

func (b *routeTraceBuilder) add(channel *models.Channel, config models.ChannelModelConfig, keysAvailable int, state string) {
	b.Candidates = append(b.Candidates, models.RouteCandidate{
		ChannelID: channel.ID, ChannelName: channel.Name, ModelConfigID: config.ID, ChannelModel: config.ChannelModel,
		Priority: config.Priority, Weight: int(normalizedWeight(config.Weight)),
		KeysAvailable: keysAvailable, KeysTotal: len(channel.ChannelKeys), State: state,
	})
}

// markStates 标记选中项与低优先级候选，并把选中项排在最前
func (b *routeTraceBuilder) markStates(selectedID uint) {
	top, found := 0, false
	for _, item := range b.Candidates {
		if item.State == models.RouteStateAvailable && (!found || item.Priority > top) {
			top, found = item.Priority, true
		}
	}
	for i := range b.Candidates {
		item := &b.Candidates[i]
		switch {
		case item.ModelConfigID == selectedID:
			item.State = models.RouteStateSelected
		case item.State == models.RouteStateAvailable && item.Priority < top:
			item.State = models.RouteStateLowerPriority
		}
	}
	b.sortAndTrim()
}

func (b *routeTraceBuilder) sortAndTrim() {
	sort.SliceStable(b.Candidates, func(i, j int) bool {
		left, right := b.Candidates[i], b.Candidates[j]
		if (left.State == models.RouteStateSelected) != (right.State == models.RouteStateSelected) {
			return left.State == models.RouteStateSelected
		}
		if left.Priority != right.Priority {
			return left.Priority > right.Priority
		}
		return left.Weight > right.Weight
	})
	if extra := len(b.Candidates) - models.RouteTraceMaxCandidates; extra > 0 {
		b.Candidates = b.Candidates[:models.RouteTraceMaxCandidates]
		b.Omitted = extra
	}
}
