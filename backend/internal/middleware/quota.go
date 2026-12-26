package middleware

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/service/quota"
)

// AccessTokenContextKey 鉴权中间件写入的令牌对象
const AccessTokenContextKey = "access_token"

// QuotaGuard 按令牌的预算、RPM/TPM 与并发上限拦截请求；
// 拒绝时按客户端协议返回 429 错误，便于 SDK 识别。
func QuotaGuard(manager *quota.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if manager == nil || c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		value, _ := c.Get(AccessTokenContextKey)
		token, _ := value.(*models.AccessToken)
		release, rejection := manager.Acquire(c.Request.Context(), token)
		if rejection != nil {
			if rejection.RetryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(int(rejection.RetryAfter.Seconds())))
			}
			errType := "rate_limit_error"
			if rejection.Code == "insufficient_quota" {
				errType = "insufficient_quota"
			}
			endpoint.AbortWithClientError(c, endpoint.ClientError{
				Status: http.StatusTooManyRequests, Message: rejection.Message, Type: errType, Code: rejection.Code, TraceID: GetTraceID(c),
			})
			return
		}
		defer release()
		c.Next()
	}
}
