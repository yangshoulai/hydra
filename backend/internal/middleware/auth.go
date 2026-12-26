package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/repository"
)

const accessTokenLastUsedUpdateInterval = time.Minute

// accessTokenLastUsedUpdater 将高频请求的 last_used_at 更新合并为每个 Token 最多每分钟一次。
// 它不持有 Gin Context，避免请求结束后使用已取消的上下文，也避免每个请求都创建写库 goroutine。
type accessTokenLastUsedUpdater struct {
	repo *repository.AccessTokenRepository

	mu       sync.Mutex
	lastSeen map[uint]time.Time
	inFlight map[uint]struct{}
}

func newAccessTokenLastUsedUpdater(repo *repository.AccessTokenRepository) *accessTokenLastUsedUpdater {
	return &accessTokenLastUsedUpdater{
		repo:     repo,
		lastSeen: make(map[uint]time.Time),
		inFlight: make(map[uint]struct{}),
	}
}

func (u *accessTokenLastUsedUpdater) Schedule(tokenID uint) {
	if u == nil || u.repo == nil || tokenID == 0 {
		return
	}

	now := time.Now()
	u.mu.Lock()
	if _, busy := u.inFlight[tokenID]; busy {
		u.mu.Unlock()
		return
	}
	if last, ok := u.lastSeen[tokenID]; ok && now.Sub(last) < accessTokenLastUsedUpdateInterval {
		u.mu.Unlock()
		return
	}
	u.inFlight[tokenID] = struct{}{}
	u.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := u.repo.UpdateLastUsed(ctx, tokenID)
		cancel()

		u.mu.Lock()
		delete(u.inFlight, tokenID)
		if err == nil {
			u.lastSeen[tokenID] = now
		}
		u.mu.Unlock()
	}()
}

// Auth 访问令牌认证中间件(用于代理接口)
func Auth(tokenRepo *repository.AccessTokenRepository, logger *slog.Logger) gin.HandlerFunc {
	lastUsedUpdater := newAccessTokenLastUsedUpdater(tokenRepo)
	return func(c *gin.Context) {
		tokenValue := requestToken(c.Request)
		if tokenValue == "" {
			abortUnauthorized(c, "Missing API key. Provide it in the Authorization header (Bearer YOUR_KEY) or the x-api-key header.")
			return
		}
		token, err := tokenRepo.FindByToken(c.Request.Context(), tokenValue)
		if err != nil {
			logger.Warn("令牌验证失败", slog.String("trace_id", GetTraceID(c)), slog.String("error", err.Error()))
			abortUnauthorized(c, "Invalid or expired API key.")
			return
		}
		if !token.IsActive() {
			abortUnauthorized(c, "This API key has been disabled.")
			return
		}

		// 按 Token 合并异步更新时间，避免高 QPS 下产生无界 goroutine 与 SQLite 写入。
		lastUsedUpdater.Schedule(token.ID)

		// 将 token 信息存储到上下文
		c.Set("access_token_id", token.ID)
		c.Set("access_token_name", token.Name)
		c.Set("access_token_allowed_models", []string(token.AllowedModels))
		c.Set(AccessTokenContextKey, token)

		c.Next()
	}
}

// requestToken 读取访问令牌：优先 Authorization: Bearer，其次 x-api-key
func requestToken(r *http.Request) string {
	if scheme, value, ok := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " "); ok && strings.EqualFold(scheme, "Bearer") {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return strings.TrimSpace(r.Header.Get("X-Api-Key"))
}

func abortUnauthorized(c *gin.Context, message string) {
	endpoint.AbortWithClientError(c, endpoint.ClientError{
		Status: http.StatusUnauthorized, Message: message, Code: "invalid_api_key", TraceID: GetTraceID(c),
	})
}
