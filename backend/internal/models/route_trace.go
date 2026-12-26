package models

// 选路依据，供请求日志解释「为什么选中这条路由」
const (
	RouteReasonSingle        = "single"         // 最高优先级层内只有一个可用候选
	RouteReasonWeighted      = "weighted"       // 最高优先级层内按权重随机
	RouteReasonSession       = "session"        // 会话粘滞
	RouteReasonSessionStrict = "session_strict" // 必须回到原路由（previous_response_id）
)

// 候选状态
const (
	RouteStateSelected       = "selected"        // 本次选中
	RouteStateAvailable      = "available"       // 同层可用但未被抽中
	RouteStateLowerPriority  = "lower_priority"  // 可用，但优先级低于当前生效层
	RouteStateFailed         = "failed"          // 本次请求中已失败
	RouteStateCircuitOpen    = "circuit_open"    // 模型配置熔断冷却中
	RouteStateKeyUnavailable = "key_unavailable" // 渠道密钥全部冷却、限流或已失败
	RouteStateProbeBusy      = "probe_busy"      // 半开探测名额被其它请求占用
)

// RouteTraceMaxCandidates 单次选路最多保留的候选数
const RouteTraceMaxCandidates = 20

// RouteTrace 一次选路的决策记录
type RouteTrace struct {
	Reason     string           `json:"reason,omitempty"`
	Probe      bool             `json:"probe,omitempty"` // 占用半开探测名额的试探请求
	Candidates []RouteCandidate `json:"candidates"`
	Omitted    int              `json:"omitted,omitempty"` // 超出上限而未记录的候选数
}

// RouteCandidate 参与选路的一条渠道模型配置
type RouteCandidate struct {
	ChannelID     uint   `json:"channel_id"`
	ChannelName   string `json:"channel_name"`
	ModelConfigID uint   `json:"model_config_id"`
	ChannelModel  string `json:"channel_model"`
	Priority      int    `json:"priority"`
	Weight        int    `json:"weight"`
	KeysAvailable int    `json:"keys_available"`
	KeysTotal     int    `json:"keys_total"`
	State         string `json:"state"`
}
