package admin

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/service/admin"
	notificationService "github.com/yangshoulai/hydra/internal/service/notification"
)

// AuthHandler 认证处理器
type AuthHandler struct {
	authService     *admin.AuthService
	logger          *slog.Logger
	notificationSvc *notificationService.Service
	loginGuard      *admin.LoginGuard
}

// NewAuthHandler 创建认证处理器
func NewAuthHandler(authService *admin.AuthService, logger *slog.Logger, notificationSvc *notificationService.Service) *AuthHandler {
	return &AuthHandler{
		authService:     authService,
		logger:          logger,
		notificationSvc: notificationSvc,
		loginGuard:      admin.NewLoginGuard(),
	}
}

// Login 管理员登录
// @Summary 管理员登录
// @Description 管理员用户登录
// @Tags 认证
// @Accept json
// @Produce json
// @Param request body admin.LoginRequest true "登录请求"
// @Success 200 {object} admin.LoginResponse
// @Failure 400 {object} map[string]any
// @Failure 401 {object} map[string]any
// @Router /admin/api/auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req admin.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logger.Warn("无效的登录请求", slog.String("error", err.Error()))
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求内容格式不正确"})
		return
	}

	source := c.ClientIP()
	if wait := h.loginGuard.RetryAfter(source); wait > 0 {
		c.Header("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		c.JSON(http.StatusTooManyRequests, gin.H{"error": fmt.Sprintf("登录失败次数过多，请 %d 分钟后再试", int(wait.Minutes())+1)})
		return
	}

	resp, err := h.authService.Login(c.Request.Context(), &req)
	if err != nil {
		if errors.Is(err, admin.ErrInvalidCredentials) {
			h.loginGuard.Fail(source)
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "用户名或密码不正确",
			})
			return
		}

		h.logger.Error("登录失败",
			slog.String("username", req.Username),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "登录失败，请稍后重试",
		})
		return
	}

	h.loginGuard.Reset(source)
	h.notifyAdminEvent(models.NotificationEventAdminLogin, "管理员登录", c, resp.User.Username)

	c.JSON(http.StatusOK, resp)
}

// ChangePassword 修改密码
// @Summary 修改密码
// @Description 修改当前登录管理员的密码
// @Tags 认证
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body admin.ChangePasswordRequest true "修改密码请求"
// @Success 200 {object} map[string]any
// @Failure 400 {object} map[string]any
// @Failure 401 {object} map[string]any
// @Router /admin/api/auth/change-password [post]
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	// 从 JWT 中间件设置的上下文中获取用户 ID
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}

	var req admin.ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logger.Warn("无效的修改密码请求",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求内容格式不正确"})
		return
	}

	tokens, err := h.authService.ChangePassword(c.Request.Context(), userID.(uint), &req)
	if err != nil {
		if errors.Is(err, admin.ErrPasswordUnchanged) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "新密码不能与当前密码相同"})
			return
		}
		if errors.Is(err, admin.ErrInvalidOldPassword) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "当前密码不正确",
			})
			return
		}

		h.logger.Error("修改密码失败", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "修改密码失败"})
		return
	}

	username, _ := c.Get("username")
	h.notifyAdminEvent(models.NotificationEventAdminPasswordChange, "管理员修改密码", c, stringValue(username))

	c.JSON(http.StatusOK, tokens)
}

// RefreshToken 刷新访问令牌
// @Summary 刷新访问令牌
// @Description 使用刷新令牌获取新的访问令牌和刷新令牌
// @Tags 认证
// @Accept json
// @Produce json
// @Param request body admin.RefreshTokenRequest true "刷新令牌请求"
// @Success 200 {object} admin.RefreshTokenResponse
// @Failure 400 {object} map[string]any
// @Failure 401 {object} map[string]any
// @Router /admin/api/auth/refresh [post]
func (h *AuthHandler) RefreshToken(c *gin.Context) {
	var req admin.RefreshTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logger.Warn("无效的刷新令牌请求", slog.String("error", err.Error()))
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求内容格式不正确"})
		return
	}

	resp, err := h.authService.RefreshToken(c.Request.Context(), &req)
	if err != nil {
		h.logger.Warn("刷新令牌失败", slog.String("error", err.Error()))
		c.JSON(http.StatusUnauthorized, gin.H{"error": "登录已失效，请重新登录"})
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *AuthHandler) notifyAdminEvent(eventType string, title string, c *gin.Context, username string) {
	if h.notificationSvc == nil {
		return
	}
	h.notificationSvc.NotifyAsync(notificationService.Event{
		Type:      eventType,
		Title:     title,
		CreatedAt: time.Now(),
		Fields: []notificationService.Field{
			{Name: "管理员", Value: username},
			{Name: "来源 IP", Value: c.ClientIP()},
			{Name: "User-Agent", Value: c.Request.UserAgent()},
		},
	})
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
