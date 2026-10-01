package proxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
)

var ErrSessionRouteUnavailable = errors.New("会话原路由不可用或关联已过期，请重新发送完整会话上下文")

type routeAffinity struct {
	ChannelID, KeyID uint
	Strict           bool
}
type sessionEntry struct {
	mu        sync.Mutex
	route     routeAffinity
	confirmed routeAffinity
	version   uint64
	touched   time.Time
	refs      int
}
type responseAffinity struct {
	route   routeAffinity
	touched time.Time
}
type sessionAffinities struct {
	mu        sync.Mutex
	entries   map[string]*sessionEntry
	responses map[string]responseAffinity
}

func newSessionAffinities() *sessionAffinities {
	return &sessionAffinities{entries: make(map[string]*sessionEntry), responses: make(map[string]responseAffinity)}
}
func sessionDigest(tokenID uint, source, id string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%s", tokenID, source, id)))
	return hex.EncodeToString(sum[:])
}

func nativeSession(headers http.Header, body []byte, protocol string) (id, source string, strict bool, previous string) {
	for _, header := range []struct{ name, source string }{{"x-claude-code-session-id", "claude_code"}, {"session-id", "codex"}, {"thread-id", "codex"}} {
		if value := strings.TrimSpace(headers.Get(header.name)); value != "" && len(value) <= 512 {
			id, source = value, header.source
			break
		}
	}
	var payload struct {
		Conversation   json.RawMessage `json:"conversation"`
		Previous       string          `json:"previous_response_id"`
		PromptCacheKey string          `json:"prompt_cache_key"`
	}
	if protocol == endpoint.TypeOpenAIResponses && json.Unmarshal(body, &payload) == nil {
		previous = payload.Previous
		var conversation string
		if json.Unmarshal(payload.Conversation, &conversation) != nil {
			var object struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(payload.Conversation, &object)
			conversation = object.ID
		}
		if conversation != "" {
			if id == "" {
				id, source = conversation, "responses_conversation"
			}
			strict = true
		}
		if id == "" && strings.Contains(strings.ToLower(headers.Get("User-Agent")), "codex") && payload.PromptCacheKey != "" {
			id, source = payload.PromptCacheKey, "codex"
		}
	}
	if len(id) > 512 {
		id, source = "", ""
	}
	return
}

func (ps *ProxyService) prepareSession(c *gin.Context, pc *ProxyContext) error {
	id, source, strict, previous := nativeSession(c.Request.Header, pc.RequestBody, pc.Endpoint.GetType())
	enabled := ps.settingService.GetBool(c.Request.Context(), models.SettingProxySessionAffinityEnabled, false)
	ttl := time.Duration(ps.settingService.GetInt(c.Request.Context(), models.SettingProxySessionAffinityTTL, 1800)) * time.Second
	pc.SessionTTL = ttl
	pc.SessionStatus = "missing"
	if strict {
		// conversation 是上游托管状态，网关尚无创建/归属查询接口，不能随机跨渠道续接。
		pc.SessionStatus = "unavailable"
		pc.SessionReason = "暂不支持外部创建的 Responses conversation，请使用完整上下文或 previous_response_id"
		return fmt.Errorf("%w：%s", ErrSessionRouteUnavailable, pc.SessionReason)
	}
	if ps.sessions == nil {
		ps.sessions = newSessionAffinities()
	}
	now := time.Now()
	cache := ps.sessions
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for k, e := range cache.entries {
		if e.refs == 0 && now.Sub(e.touched) > ttl {
			delete(cache.entries, k)
		}
	}
	for k, e := range cache.responses {
		if now.Sub(e.touched) > ttl {
			delete(cache.responses, k)
		}
	}
	if previous != "" {
		key := sessionDigest(getAccessTokenIDFromContext(c), "response", previous)
		binding, ok := cache.responses[key]
		if !ok {
			pc.SessionStatus = "unavailable"
			pc.SessionReason = "previous_response_id 归属未知或已过期"
			return ErrSessionRouteUnavailable
		}
		pc.RequiredRoute = &routeAffinity{ChannelID: binding.route.ChannelID, KeyID: binding.route.KeyID, Strict: true}
		cache.responses[key] = responseAffinity{route: binding.route, touched: now}
	}
	if !enabled {
		pc.SessionStatus = "disabled"
		return nil
	}
	if id == "" {
		// Cherry Studio 等通用 OpenAI 客户端通常不发送会话字段。
		// 使用访问令牌本身作为粘滞范围，避免把不同会话错误合并；未完成鉴权时不建立共享绑定。
		if tokenID := getAccessTokenIDFromContext(c); tokenID > 0 {
			id, source = "access-token", "access_token"
			pc.SessionStatus = "token_new"
		} else {
			return nil
		}
	}
	key := sessionDigest(getAccessTokenIDFromContext(c), source, id)
	pc.SessionHash = key
	pc.SessionSource = source
	pc.SessionStatus = "new"
	entry := cache.entries[key]
	if entry == nil {
		if len(cache.entries) >= 4096 {
			oldestKey := ""
			var oldest time.Time
			for k, e := range cache.entries {
				if e.refs == 0 && (oldestKey == "" || e.touched.Before(oldest)) {
					oldestKey, oldest = k, e.touched
				}
			}
			if oldestKey == "" {
				pc.SessionStatus = "capacity"
				return nil
			}
			delete(cache.entries, oldestKey)
		}
		entry = &sessionEntry{touched: now}
		cache.entries[key] = entry
	}
	entry.refs++
	entry.touched = now
	pc.SessionEntry = entry
	pc.SessionStrict = strict
	return nil
}

// 选路时暂存绑定以供并发请求复用，失败仅回滚自己仍持有的版本。
func (ps *ProxyService) finishSessionAttempt(pc *ProxyContext, attempt *AttemptRecord) {
	if pc.SessionEntry == nil {
		return
	}
	entry := pc.SessionEntry
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.version != pc.SessionVersion {
		return
	}
	if attempt.Success {
		entry.confirmed = entry.route
	} else {
		entry.route = entry.confirmed
	}
}

func (ps *ProxyService) releaseSession(pc *ProxyContext) {
	if pc.SessionEntry == nil {
		return
	}
	ps.sessions.mu.Lock()
	pc.SessionEntry.refs--
	pc.SessionEntry.touched = time.Now()
	ps.sessions.mu.Unlock()
}

func (ps *ProxyService) routeWithSession(ctx context.Context, pc *ProxyContext) (*RouteResult, error) {
	entry := pc.SessionEntry
	if entry == nil {
		return ps.loadBalancer.Route(ctx, pc)
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	preferred := entry.route
	if pc.RequiredRoute != nil {
		preferred = *pc.RequiredRoute
	}
	if pc.SessionStrict {
		preferred.Strict = true
	}
	pc.PreferredRoute = &preferred
	result, err := ps.loadBalancer.Route(ctx, pc)
	pc.PreferredRoute = nil
	if err != nil {
		if preferred.Strict {
			return nil, ErrSessionRouteUnavailable
		}
		return nil, err
	}
	if preferred.ChannelID > 0 {
		if preferred.ChannelID == result.Channel.ID && preferred.KeyID == result.Key.ID {
			pc.SessionStatus = "hit"
		} else {
			pc.SessionStatus = "fallback"
			pc.SessionReason = "原渠道、密钥或模型能力不可用"
		}
	}
	entry.route = routeAffinity{ChannelID: result.Channel.ID, KeyID: result.Key.ID, Strict: pc.SessionStrict}
	entry.version++
	pc.SessionVersion = entry.version
	return result, nil
}

func (ps *ProxyService) rememberResponse(c *gin.Context, pc *ProxyContext, attempt *AttemptRecord) {
	if attempt.ResponseID == "" || attempt.ChannelID == 0 || ps.sessions == nil {
		return
	}
	cache := ps.sessions
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if len(cache.responses) >= 8192 {
		oldestKey := ""
		var oldest time.Time
		for k, v := range cache.responses {
			if oldestKey == "" || v.touched.Before(oldest) {
				oldestKey, oldest = k, v.touched
			}
		}
		delete(cache.responses, oldestKey)
	}
	cache.responses[sessionDigest(getAccessTokenIDFromContext(c), "response", attempt.ResponseID)] = responseAffinity{route: routeAffinity{ChannelID: attempt.ChannelID, KeyID: attempt.KeyID, Strict: true}, touched: time.Now()}
}
