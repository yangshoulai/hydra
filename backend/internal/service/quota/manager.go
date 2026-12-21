// Package quota 实现访问令牌级别的预算、RPM/TPM 与并发限制。
//
// 所有计数仅保存在内存中（单实例部署），重启后 RPM/TPM 窗口与并发计数清零；
// 预算消耗在首次使用时从数据库加载，之后按每次上游尝试的估算费用增量累加。
package quota

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
)

const (
	windowSeconds = 60
	stateIdleTTL  = time.Hour
	sweepInterval = 5 * time.Minute
)

// Rejection 描述一次被配额拒绝的原因，字段直接用于构造 OpenAI 风格错误响应。
type Rejection struct {
	Code       string // rate_limit_exceeded / insufficient_quota / concurrency_limit_exceeded
	Message    string
	RetryAfter time.Duration // 0 表示不建议重试
}

func (r *Rejection) Error() string { return r.Message }

// Limits 令牌配额配置
type Limits struct {
	BudgetUSD      *float64
	BudgetPeriod   string
	RPM            int
	TPM            int
	MaxConcurrency int
}

// LimitsOf 从令牌模型提取配额
func LimitsOf(token *models.AccessToken) Limits {
	if token == nil {
		return Limits{}
	}
	return Limits{
		BudgetUSD:      token.BudgetUSD,
		BudgetPeriod:   NormalizePeriod(token.BudgetPeriod),
		RPM:            token.RPMLimit,
		TPM:            token.TPMLimit,
		MaxConcurrency: token.MaxConcurrency,
	}
}

// Unlimited 是否完全没有配额限制
func (l Limits) Unlimited() bool {
	return (l.BudgetUSD == nil || *l.BudgetUSD <= 0) && l.RPM <= 0 && l.TPM <= 0 && l.MaxConcurrency <= 0
}

func (l Limits) hasBudget() bool { return l.BudgetUSD != nil && *l.BudgetUSD > 0 }

// NormalizePeriod 规范化预算周期
func NormalizePeriod(period string) string {
	switch period {
	case models.BudgetPeriodMonthly, models.BudgetPeriodDaily:
		return period
	default:
		return models.BudgetPeriodTotal
	}
}

// PeriodStart 返回预算周期起点（UTC）；total 周期返回 nil。
func PeriodStart(period string, now time.Time) *time.Time {
	now = now.UTC()
	var start time.Time
	switch NormalizePeriod(period) {
	case models.BudgetPeriodMonthly:
		start = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	case models.BudgetPeriodDaily:
		start = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	default:
		return nil
	}
	return &start
}

// SpendSource 读取令牌在某周期内的已消耗费用。since 为 nil 表示累计。
type SpendSource interface {
	SpentSince(ctx context.Context, tokenID uint, since *time.Time) (float64, error)
}

// AlertFunc 预算告警回调；level 为 80 或 100。
type AlertFunc func(tokenID uint, tokenName string, level int, spent, budget float64, period string)

type bucket struct {
	sec      int64
	requests int
	tokens   int64
}

type tokenState struct {
	name     string
	limits   Limits
	window   [windowSeconds]bucket
	inflight int
	lastSeen time.Time

	periodKey   string
	spent       float64
	spentLoaded bool
	alertLevel  int
}

// Manager 令牌配额管理器
type Manager struct {
	mu        sync.Mutex
	tokens    map[uint]*tokenState
	spend     SpendSource
	alert     AlertFunc
	now       func() time.Time
	lastSweep time.Time
}

// NewManager 创建配额管理器
func NewManager(spend SpendSource, alert AlertFunc) *Manager {
	return &Manager{tokens: make(map[uint]*tokenState), spend: spend, alert: alert, now: time.Now}
}

// Acquire 在请求进入时检查配额；通过时返回 release，请求结束后必须调用。
func (m *Manager) Acquire(ctx context.Context, token *models.AccessToken) (func(), *Rejection) {
	noop := func() {}
	if m == nil || token == nil || token.ID == 0 {
		return noop, nil
	}
	limits := LimitsOf(token)
	if limits.Unlimited() {
		return noop, nil
	}
	now := m.now()

	if limits.hasBudget() {
		// 读取失败时放行，避免数据库抖动导致全部请求失败
		_ = m.ensureSpentLoaded(ctx, token.ID, limits, now)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweepLocked(now)
	state := m.stateLocked(token.ID)
	state.name = token.Name
	state.limits = limits
	state.lastSeen = now

	if limits.hasBudget() && state.spentLoaded && state.periodKey == periodKey(limits.BudgetPeriod, now) && state.spent >= *limits.BudgetUSD {
		return noop, &Rejection{
			Code:    "insufficient_quota",
			Message: fmt.Sprintf("token budget exceeded: spent $%.4f of $%.4f (%s)", state.spent, *limits.BudgetUSD, limits.BudgetPeriod),
		}
	}
	if limits.MaxConcurrency > 0 && state.inflight >= limits.MaxConcurrency {
		return noop, &Rejection{
			Code:       "concurrency_limit_exceeded",
			Message:    "too many concurrent requests for this token (limit " + strconv.Itoa(limits.MaxConcurrency) + ")",
			RetryAfter: time.Second,
		}
	}
	requests, tokens, oldest := state.windowTotals(now)
	if limits.RPM > 0 && requests >= limits.RPM {
		return noop, &Rejection{
			Code:       "rate_limit_exceeded",
			Message:    "rate limit exceeded: " + strconv.Itoa(limits.RPM) + " requests per minute",
			RetryAfter: retryAfterFrom(oldest, now),
		}
	}
	if limits.TPM > 0 && tokens >= int64(limits.TPM) {
		return noop, &Rejection{
			Code:       "rate_limit_exceeded",
			Message:    "rate limit exceeded: " + strconv.Itoa(limits.TPM) + " tokens per minute",
			RetryAfter: retryAfterFrom(oldest, now),
		}
	}

	state.bucketAt(now).requests++
	state.inflight++
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			if s, ok := m.tokens[token.ID]; ok && s.inflight > 0 {
				s.inflight--
			}
			m.mu.Unlock()
		})
	}, nil
}

// AddUsage 记录一次上游尝试的 token 消耗与估算费用（含重试）。
func (m *Manager) AddUsage(tokenID uint, tokens int64, cost *float64) {
	if m == nil || tokenID == 0 {
		return
	}
	now := m.now()
	var fire func()
	m.mu.Lock()
	state, ok := m.tokens[tokenID]
	if !ok {
		m.mu.Unlock()
		return
	}
	if tokens > 0 {
		state.bucketAt(now).tokens += tokens
	}
	limits := state.limits
	if cost != nil && *cost > 0 && state.spentLoaded && state.periodKey == periodKey(limits.BudgetPeriod, now) {
		state.spent += *cost
		if limits.hasBudget() && m.alert != nil {
			level := alertLevelFor(state.spent, *limits.BudgetUSD)
			if level > state.alertLevel {
				state.alertLevel = level
				name, spent, budget, period := state.name, state.spent, *limits.BudgetUSD, limits.BudgetPeriod
				fire = func() { m.alert(tokenID, name, level, spent, budget, period) }
			}
		}
	}
	m.mu.Unlock()
	if fire != nil {
		fire()
	}
}

// Invalidate 令牌配置或用量被管理员修改后丢弃缓存的消耗（保留并发计数）。
func (m *Manager) Invalidate(tokenID uint) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if state, ok := m.tokens[tokenID]; ok {
		state.spentLoaded = false
		state.periodKey = ""
		state.alertLevel = 0
	}
}

// Snapshot 令牌当前配额使用情况（供管理后台展示）
type Snapshot struct {
	RequestsLastMinute int      `json:"requests_last_minute"`
	TokensLastMinute   int64    `json:"tokens_last_minute"`
	InFlight           int      `json:"in_flight"`
	PeriodSpentUSD     *float64 `json:"period_spent_usd"`
}

// Snapshot 返回令牌的实时配额使用；未跟踪的令牌返回零值。
func (m *Manager) Snapshot(tokenID uint) Snapshot {
	if m == nil {
		return Snapshot{}
	}
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.tokens[tokenID]
	if !ok {
		return Snapshot{}
	}
	requests, tokens, _ := state.windowTotals(now)
	snap := Snapshot{RequestsLastMinute: requests, TokensLastMinute: tokens, InFlight: state.inflight}
	if state.spentLoaded && state.periodKey == periodKey(state.limits.BudgetPeriod, now) {
		spent := state.spent
		snap.PeriodSpentUSD = &spent
	}
	return snap
}

func (m *Manager) ensureSpentLoaded(ctx context.Context, tokenID uint, limits Limits, now time.Time) error {
	period := limits.BudgetPeriod
	key := periodKey(period, now)
	m.mu.Lock()
	state := m.stateLocked(tokenID)
	loaded := state.spentLoaded && state.periodKey == key
	m.mu.Unlock()
	if loaded || m.spend == nil {
		return nil
	}
	spent, err := m.spend.SpentSince(ctx, tokenID, PeriodStart(period, now))
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state = m.stateLocked(tokenID)
	if state.spentLoaded && state.periodKey == key {
		return nil
	}
	state.spent = spent
	state.spentLoaded = true
	state.periodKey = key
	state.alertLevel = 0
	if limits.hasBudget() {
		// 加载时已超过的告警级别不重复发送（例如服务重启）
		state.alertLevel = alertLevelFor(spent, *limits.BudgetUSD)
	}
	return nil
}

func (m *Manager) stateLocked(tokenID uint) *tokenState {
	state, ok := m.tokens[tokenID]
	if !ok {
		state = &tokenState{lastSeen: m.now()}
		m.tokens[tokenID] = state
	}
	return state
}

func (m *Manager) sweepLocked(now time.Time) {
	if now.Sub(m.lastSweep) < sweepInterval {
		return
	}
	m.lastSweep = now
	for id, state := range m.tokens {
		if state.inflight == 0 && now.Sub(state.lastSeen) > stateIdleTTL {
			delete(m.tokens, id)
		}
	}
}

func (s *tokenState) bucketAt(now time.Time) *bucket {
	sec := now.Unix()
	b := &s.window[sec%windowSeconds]
	if b.sec != sec {
		*b = bucket{sec: sec}
	}
	return b
}

// windowTotals 汇总最近 60 秒的请求数与 token 数，并返回窗口内最早的有效秒。
func (s *tokenState) windowTotals(now time.Time) (int, int64, int64) {
	cutoff := now.Unix() - windowSeconds + 1
	requests, tokens := 0, int64(0)
	oldest := int64(0)
	for i := range s.window {
		b := s.window[i]
		if b.sec < cutoff || (b.requests == 0 && b.tokens == 0) {
			continue
		}
		requests += b.requests
		tokens += b.tokens
		if oldest == 0 || b.sec < oldest {
			oldest = b.sec
		}
	}
	return requests, tokens, oldest
}

func retryAfterFrom(oldest int64, now time.Time) time.Duration {
	if oldest == 0 {
		return time.Second
	}
	wait := time.Duration(oldest+windowSeconds-now.Unix()) * time.Second
	if wait < time.Second {
		wait = time.Second
	}
	return wait
}

func periodKey(period string, now time.Time) string {
	start := PeriodStart(period, now)
	if start == nil {
		return models.BudgetPeriodTotal
	}
	return start.Format("2006-01-02")
}

func alertLevelFor(spent, budget float64) int {
	switch {
	case budget <= 0:
		return 0
	case spent >= budget:
		return 100
	case spent >= budget*0.8:
		return 80
	default:
		return 0
	}
}
