package admin

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"crypto/rand"
	"encoding/base64"
	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"github.com/yangshoulai/hydra/internal/service/quota"
	"log/slog"
)

// TokensHandler 访问令牌管理处理器
type TokensHandler struct {
	logger    *slog.Logger
	tokenRepo *repository.AccessTokenRepository
	logRepo   *repository.RequestLogRepository
	quota     *quota.Manager
}

// NewTokensHandler 创建访问令牌管理处理器
func NewTokensHandler(
	logger *slog.Logger,
	tokenRepo *repository.AccessTokenRepository,
	logRepo *repository.RequestLogRepository,
	quotaManager *quota.Manager,
) *TokensHandler {
	return &TokensHandler{
		logger:    logger,
		tokenRepo: tokenRepo,
		logRepo:   logRepo,
		quota:     quotaManager,
	}
}

// TokenLimits 令牌配额字段（创建、更新与列表共用）
type TokenLimits struct {
	BudgetUSD      *float64 `json:"budget_usd" binding:"omitempty,gte=0"`
	BudgetPeriod   string   `json:"budget_period" binding:"omitempty,oneof=total monthly daily"`
	RPMLimit       int      `json:"rpm_limit" binding:"omitempty,min=0,max=1000000"`
	TPMLimit       int      `json:"tpm_limit" binding:"omitempty,min=0,max=1000000000"`
	MaxConcurrency int      `json:"max_concurrency" binding:"omitempty,min=0,max=10000"`
}

func (l TokenLimits) apply(token *models.AccessToken) {
	token.BudgetUSD = nil
	if l.BudgetUSD != nil && *l.BudgetUSD > 0 {
		budget := *l.BudgetUSD
		token.BudgetUSD = &budget
	}
	token.BudgetPeriod = quota.NormalizePeriod(l.BudgetPeriod)
	token.RPMLimit = l.RPMLimit
	token.TPMLimit = l.TPMLimit
	token.MaxConcurrency = l.MaxConcurrency
}

func limitsOf(token *models.AccessToken) TokenLimits {
	return TokenLimits{
		BudgetUSD: token.BudgetUSD, BudgetPeriod: quota.NormalizePeriod(token.BudgetPeriod),
		RPMLimit: token.RPMLimit, TPMLimit: token.TPMLimit, MaxConcurrency: token.MaxConcurrency,
	}
}

// TokenListResponse 令牌列表响应
type TokenListResponse struct {
	ID               uint     `json:"id"`
	Name             string   `json:"name"`
	Token            string   `json:"token"`         // 明文令牌（用于复制）
	TokenPreview     string   `json:"token_preview"` // 脱敏令牌（前8位+***+后4位）
	Status           string   `json:"status"`
	CreatedAt        string   `json:"created_at"`
	LastUsedAt       *string  `json:"last_used_at,omitempty"`
	ExpiresAt        *string  `json:"expires_at,omitempty"` // 过期时间
	PromptTokens     int64    `json:"prompt_tokens"`
	CompletionTokens int64    `json:"completion_tokens"`
	CostUSD          float64  `json:"cost_usd"`
	AllowedModels    []string `json:"allowed_models"`
	TokenLimits
	Quota quota.Snapshot `json:"quota"`
}

// TokenListRequest 令牌列表请求
type TokenListRequest struct {
	Page      int    `form:"page" binding:"omitempty,min=1"`
	PageSize  int    `form:"page_size" binding:"omitempty,min=1,max=1000"`
	Name      string `form:"name" binding:"omitempty,max=20"`                                     // 名称过滤
	Status    string `form:"status" binding:"omitempty,oneof=active disabled"`                    // 状态过滤
	Token     string `form:"token" binding:"omitempty,max=255"`                                   // 令牌过滤
	SortBy    string `form:"sort_by" binding:"omitempty,oneof=id status created_at last_used_at"` // 排序字段
	SortOrder string `form:"sort_order" binding:"omitempty,oneof=asc desc"`                       // 排序方向
}

// TokenListData 令牌列表数据响应
type TokenListData struct {
	Total    int64               `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
	Items    []TokenListResponse `json:"items"`
}

// CreateTokenRequest 创建令牌请求
type CreateTokenRequest struct {
	Name          string   `json:"name" binding:"required,max=20"`
	ExpiresAt     string   `json:"expires_at,omitempty"` // 过期时间，格式：2006-01-02 15:04:05，空字符串表示永不过期
	AllowedModels []string `json:"allowed_models,omitempty"`
	TokenLimits
}

// UpdateTokenModelsRequest 更新令牌模型权限
// 空数组表示取消限制（可访问全部模型）
type UpdateTokenModelsRequest struct {
	AllowedModels []string `json:"allowed_models"`
}

// CreateTokenResponse 创建令牌响应
type CreateTokenResponse struct {
	ID           uint   `json:"id"`
	Name         string `json:"name"`
	TokenPreview string `json:"token_preview"` // 脱敏令牌
	AccessToken  string `json:"access_token"`  // 明文令牌，仅在创建时返回
	CreatedAt    string `json:"created_at"`
	Message      string `json:"message"`
}

// GetTokens 获取令牌列表
// GET /admin/api/tokens
func (h *TokensHandler) GetTokens(c *gin.Context) {
	var req TokenListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		h.logger.Warn("invalid token list request",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request parameters",
		})
		return
	}

	// 设置默认值
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}

	// 计算偏移量
	offset := (req.Page - 1) * req.PageSize

	// 构建过滤条件
	var filter *repository.AccessTokenFilter
	if req.Name != "" || req.Status != "" || req.Token != "" {
		filter = &repository.AccessTokenFilter{
			Name:   req.Name,
			Status: req.Status,
			Token:  req.Token,
		}
	}

	// 构建排序选项
	var sortOpts *repository.AccessTokenSortOptions
	if req.SortBy != "" {
		sortOpts = &repository.AccessTokenSortOptions{
			Field:     req.SortBy,
			Direction: req.SortOrder,
		}
		if sortOpts.Direction == "" {
			sortOpts.Direction = "desc" // 默认降序
		}
	}

	// 查询令牌列表
	tokens, total, err := h.tokenRepo.ListWithFilter(c.Request.Context(), offset, req.PageSize, filter, sortOpts)
	if err != nil {
		h.logger.Error("查询令牌列表异常", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to get tokens",
		})
		return
	}

	// 转换为响应格式
	items := make([]TokenListResponse, 0, len(tokens))
	for _, token := range tokens {
		var lastUsedAt *string
		if token.LastUsedAt != nil {
			formatted := token.LastUsedAt.Format("2006-01-02 15:04:05")
			lastUsedAt = &formatted
		}

		var expiresAt *string
		if token.ExpiresAt != nil {
			formatted := token.ExpiresAt.Format("2006-01-02 15:04:05")
			expiresAt = &formatted
		}

		items = append(items, TokenListResponse{
			ID:               token.ID,
			Name:             token.Name,
			Token:            token.Token,
			TokenPreview:     token.TokenPreview,
			Status:           token.Status,
			CreatedAt:        token.CreatedAt.Format("2006-01-02 15:04:05"),
			LastUsedAt:       lastUsedAt,
			ExpiresAt:        expiresAt,
			PromptTokens:     token.PromptTokens,
			CompletionTokens: token.CompletionTokens,
			CostUSD:          token.CostUSD,
			AllowedModels:    []string(token.AllowedModels),
			TokenLimits:      limitsOf(token),
			Quota:            h.quota.Snapshot(token.ID),
		})
	}

	c.JSON(http.StatusOK, TokenListData{
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
		Items:    items,
	})
}

// CreateToken 创建新令牌
// POST /admin/api/tokens
func (h *TokensHandler) CreateToken(c *gin.Context) {
	var req CreateTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request body",
			"message": err.Error(),
		})
		return
	}

	// 检查名称是否已存在
	existingTokens, err := h.tokenRepo.List(c.Request.Context())
	if err == nil {
		for _, token := range existingTokens {
			if token.Name == req.Name {
				c.JSON(http.StatusConflict, gin.H{
					"error":   "Token name already exists",
					"message": fmt.Sprintf("Token name '%s' is already in use", req.Name),
				})
				return
			}
		}
	}

	// 生成随机令牌
	accessToken, err := generateAccessToken()
	if err != nil {
		h.logger.Error("创建访问令牌异常", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to generate access token",
		})
		return
	}

	// 生成脱敏预览
	tokenPreview := models.MaskToken(accessToken)

	// 解析过期时间
	var expiresAt *time.Time
	if req.ExpiresAt != "" {
		parsedTime, err := time.Parse("2006-01-02 15:04:05", req.ExpiresAt)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   "Invalid expires_at format",
				"message": "expires_at must be in format: YYYY-MM-DD HH:MM:SS",
			})
			return
		}
		// 验证过期时间必须在未来
		if parsedTime.Before(time.Now()) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   "Invalid expires_at",
				"message": "expires_at must be in the future",
			})
			return
		}
		expiresAt = &parsedTime
	}

	// 创建令牌记录（存储哈希值和明文）
	token := &models.AccessToken{
		Token:         accessToken,
		TokenHash:     models.HashToken(accessToken),
		TokenPreview:  tokenPreview,
		Status:        "active",
		Name:          req.Name,
		ExpiresAt:     expiresAt,
		AllowedModels: sanitizeAllowedModels(req.AllowedModels),
	}
	req.TokenLimits.apply(token)

	if err := h.tokenRepo.Create(c.Request.Context(), token); err != nil {
		h.logger.Error("创建令牌异常",
			slog.String("name", req.Name),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to create token",
		})
		return
	}

	h.logger.Info("访问令牌已创建",
		slog.Int64("token_id", int64(token.ID)),
		slog.String("name", token.Name),
		slog.Bool("has_expiration", expiresAt != nil),
	)

	// 返回明文令牌（仅在创建时返回一次）
	c.JSON(http.StatusCreated, gin.H{
		"data": CreateTokenResponse{
			ID:           token.ID,
			Name:         token.Name,
			TokenPreview: tokenPreview,
			AccessToken:  accessToken, // 明文令牌
			CreatedAt:    token.CreatedAt.Format("2006-01-02 15:04:05"),
			Message:      "Token created successfully",
		},
	})
}

// DeleteToken 删除令牌
// DELETE /admin/api/tokens/:id
func (h *TokensHandler) DeleteToken(c *gin.Context) {
	idStr := c.Param("id")
	var id uint
	if _, err := fmt.Sscanf(idStr, "%d", &id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid token ID",
		})
		return
	}

	// 检查令牌是否存在
	token, err := h.tokenRepo.FindByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Token not found",
		})
		return
	}

	// 删除令牌
	if err := h.tokenRepo.Delete(c.Request.Context(), id); err != nil {
		h.logger.Error("删除令牌异常",
			slog.Int64("token_id", int64(id)),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to delete token",
		})
		return
	}

	h.logger.Info("访问令牌已删除",
		slog.Int64("token_id", int64(id)),
		slog.String("name", token.Name),
	)

	c.JSON(http.StatusOK, gin.H{
		"message": "Token deleted successfully",
	})
}

// ToggleTokenStatus 切换令牌状态
// PATCH /admin/api/tokens/:id/toggle
func (h *TokensHandler) ToggleTokenStatus(c *gin.Context) {
	idStr := c.Param("id")
	var id uint
	if _, err := fmt.Sscanf(idStr, "%d", &id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid token ID",
		})
		return
	}

	// 获取令牌
	token, err := h.tokenRepo.FindByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Token not found",
		})
		return
	}

	// 切换状态
	newStatus := "active"
	if token.Status == "active" {
		newStatus = "disabled"
	}

	if err := h.tokenRepo.ToggleStatus(c.Request.Context(), id, newStatus); err != nil {
		h.logger.Error("切换令牌状态异常",
			slog.Int64("token_id", int64(id)),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to toggle token status",
		})
		return
	}

	h.logger.Info("访问令牌状态已切换",
		slog.Int64("token_id", int64(id)),
		slog.String("new_status", newStatus),
	)

	c.JSON(http.StatusOK, gin.H{
		"message": "Token status updated successfully",
		"data": gin.H{
			"id":     token.ID,
			"status": newStatus,
		},
	})
}

// UpdateTokenModels 更新令牌可访问模型
// PATCH /admin/api/tokens/:id/models
func (h *TokensHandler) UpdateTokenModels(c *gin.Context) {
	idStr := c.Param("id")
	var id uint
	if _, err := fmt.Sscanf(idStr, "%d", &id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid token ID",
		})
		return
	}

	var req UpdateTokenModelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request body",
		})
		return
	}

	token, err := h.tokenRepo.FindByID(c.Request.Context(), id)
	if err != nil || token == nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Token not found",
		})
		return
	}

	token.AllowedModels = sanitizeAllowedModels(req.AllowedModels)
	if err := h.tokenRepo.Update(c.Request.Context(), token); err != nil {
		h.logger.Error("更新令牌模型权限异常",
			slog.Int64("token_id", int64(id)),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to update token models",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":        "Token model permissions updated successfully",
		"allowed_models": []string(token.AllowedModels),
	})
}

// RegisterRoutes 注册路由
func (h *TokensHandler) RegisterRoutes(router *gin.RouterGroup) {
	tokens := router.Group("/tokens")
	{
		tokens.GET("", h.GetTokens)
		tokens.POST("", h.CreateToken)
		tokens.DELETE("/:id", h.DeleteToken)
		tokens.PATCH("/:id/toggle", h.ToggleTokenStatus)
		tokens.PATCH("/:id/models", h.UpdateTokenModels)
		tokens.PATCH("/:id/limits", h.UpdateTokenLimits)
		tokens.GET("/:id/usage", h.GetTokenUsage)
	}
}

func sanitizeAllowedModels(raw []string) models.AllowedModels {
	if len(raw) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(raw))
	normalized := make([]string, 0, len(raw))
	for _, item := range raw {
		model := strings.TrimSpace(item)
		if model == "" {
			continue
		}
		if _, ok := seen[model]; ok {
			continue
		}
		seen[model] = struct{}{}
		normalized = append(normalized, model)
	}

	if len(normalized) == 0 {
		return nil
	}

	return models.AllowedModels(normalized)
}

// generateAccessToken 生成随机访问令牌
func generateAccessToken() (string, error) {
	// 生成 32 字节随机数据
	randomBytes := make([]byte, 32)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}

	// Base64 编码
	accessToken := base64.URLEncoding.EncodeToString(randomBytes)

	// 添加前缀 "hydra-"
	return "hydra-" + accessToken, nil
}

// UpdateTokenLimits 更新令牌配额
// PATCH /admin/api/tokens/:id/limits
func (h *TokensHandler) UpdateTokenLimits(c *gin.Context) {
	var id uint
	if _, err := fmt.Sscanf(c.Param("id"), "%d", &id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid token ID"})
		return
	}
	var req TokenLimits
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body", "message": err.Error()})
		return
	}
	token, err := h.tokenRepo.FindByID(c.Request.Context(), id)
	if err != nil || token == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Token not found"})
		return
	}
	req.apply(token)
	if err := h.tokenRepo.Update(c.Request.Context(), token); err != nil {
		h.logger.Error("更新令牌配额异常", slog.Int64("token_id", int64(id)), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update token limits"})
		return
	}
	h.quota.Invalidate(id)
	c.JSON(http.StatusOK, gin.H{"message": "Token limits updated successfully", "data": limitsOf(token)})
}

// GetTokenUsage 令牌用量报表（按日趋势、按模型费用、最近错误）
// GET /admin/api/tokens/:id/usage?days=7
func (h *TokensHandler) GetTokenUsage(c *gin.Context) {
	var id uint
	if _, err := fmt.Sscanf(c.Param("id"), "%d", &id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid token ID"})
		return
	}
	days := 7
	if _, err := fmt.Sscanf(c.DefaultQuery("days", "7"), "%d", &days); err != nil || days < 1 || days > 90 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "days 必须在 1-90 之间"})
		return
	}
	token, err := h.tokenRepo.FindByID(c.Request.Context(), id)
	if err != nil || token == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Token not found"})
		return
	}
	now := time.Now()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1))
	report, err := h.logRepo.BuildTokenUsageReport(c.Request.Context(), id, since)
	if err != nil {
		h.logger.Error("查询令牌用量异常", slog.Int64("token_id", int64(id)), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load token usage"})
		return
	}
	var periodSpent *float64
	if start := quota.PeriodStart(token.BudgetPeriod, now); start != nil || token.BudgetUSD != nil {
		if spent, err := h.tokenRepo.SpentSince(c.Request.Context(), id, start); err == nil {
			periodSpent = &spent
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"daily": report.Daily, "by_model": report.ByModel, "recent_errors": report.RecentErrors,
		"limits": limitsOf(token), "quota": h.quota.Snapshot(id), "period_spent_usd": periodSpent,
	}})
}
