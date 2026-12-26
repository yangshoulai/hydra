package admin

import (
	"errors"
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
	ID               uint       `json:"id"`
	Name             string     `json:"name"`
	Token            string     `json:"token"`         // 明文令牌（用于复制）
	TokenPreview     string     `json:"token_preview"` // 脱敏令牌（前8位+***+后4位）
	Status           string     `json:"status"`
	CreatedAt        time.Time  `json:"created_at"`
	LastUsedAt       *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"` // 过期时间
	PromptTokens     int64      `json:"prompt_tokens"`
	CompletionTokens int64      `json:"completion_tokens"`
	CostUSD          float64    `json:"cost_usd"`
	AllowedModels    []string   `json:"allowed_models"`
	TokenLimits
	Quota quota.Snapshot `json:"quota"`
}

// TokenListRequest 令牌列表请求
type TokenListRequest struct {
	Page      int    `form:"page" binding:"omitempty,min=1"`
	PageSize  int    `form:"page_size" binding:"omitempty,min=1,max=1000"`
	Name      string `form:"name" binding:"omitempty,max=100"`                                    // 名称过滤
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
	Name          string   `json:"name" binding:"required,max=50"`
	ExpiresAt     string   `json:"expires_at,omitempty"` // 过期时间（RFC 3339），空字符串表示永不过期
	AllowedModels []string `json:"allowed_models,omitempty"`
	TokenLimits
}

// UpdateTokenRequest 更新令牌；未出现的字段保持不变
type UpdateTokenRequest struct {
	Name          *string      `json:"name" binding:"omitempty,max=50"`
	Status        *string      `json:"status" binding:"omitempty,oneof=active disabled"`
	ExpiresAt     *string      `json:"expires_at"`     // 空字符串表示永不过期
	AllowedModels *[]string    `json:"allowed_models"` // 空数组表示不限制模型
	Limits        *TokenLimits `json:"limits"`
}

// CreateTokenResponse 创建令牌响应
type CreateTokenResponse struct {
	ID           uint      `json:"id"`
	Name         string    `json:"name"`
	TokenPreview string    `json:"token_preview"` // 脱敏令牌
	AccessToken  string    `json:"access_token"`  // 明文令牌
	CreatedAt    time.Time `json:"created_at"`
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
			"error": "查询参数无效",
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
			"error": "获取访问令牌失败",
		})
		return
	}

	// 转换为响应格式
	items := make([]TokenListResponse, 0, len(tokens))
	for _, token := range tokens {
		items = append(items, TokenListResponse{
			ID:               token.ID,
			Name:             token.Name,
			Token:            token.Token,
			TokenPreview:     token.TokenPreview,
			Status:           token.Status,
			CreatedAt:        token.CreatedAt,
			LastUsedAt:       token.LastUsedAt,
			ExpiresAt:        token.ExpiresAt,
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
			"error":   "请求内容格式不正确",
			"message": err.Error(),
		})
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	if !h.checkName(c, req.Name, 0) {
		return
	}
	expiresAt, err := parseExpiresAt(req.ExpiresAt)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// 生成随机令牌
	accessToken, err := generateAccessToken()
	if err != nil {
		h.logger.Error("创建访问令牌异常", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "生成访问令牌失败",
		})
		return
	}

	// 生成脱敏预览
	tokenPreview := models.MaskToken(accessToken)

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
			"error": "创建访问令牌失败",
		})
		return
	}

	h.logger.Info("访问令牌已创建",
		slog.Int64("token_id", int64(token.ID)),
		slog.String("name", token.Name),
		slog.Bool("has_expiration", expiresAt != nil),
	)

	c.JSON(http.StatusCreated, gin.H{
		"data": CreateTokenResponse{
			ID:           token.ID,
			Name:         token.Name,
			TokenPreview: tokenPreview,
			AccessToken:  accessToken, // 明文令牌
			CreatedAt:    token.CreatedAt,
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
			"error": "访问令牌 ID 无效",
		})
		return
	}

	// 检查令牌是否存在
	token, err := h.tokenRepo.FindByID(c.Request.Context(), id)
	if err != nil || token == nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "访问令牌不存在",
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
			"error": "删除访问令牌失败",
		})
		return
	}

	h.logger.Info("访问令牌已删除",
		slog.Int64("token_id", int64(id)),
		slog.String("name", token.Name),
	)

	c.JSON(http.StatusOK, gin.H{
		"message": "访问令牌已删除",
	})
}

// checkName 校验令牌名称并检查重名，不通过时已写出响应
func (h *TokensHandler) checkName(c *gin.Context, name string, excludeID uint) bool {
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写令牌名称"})
		return false
	}
	exists, err := h.tokenRepo.ExistsByName(c.Request.Context(), name, excludeID)
	if err != nil {
		h.logger.Error("检查令牌名称异常", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "检查令牌名称失败"})
		return false
	}
	if exists {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("令牌名称「%s」已存在", name)})
		return false
	}
	return true
}

// parseExpiresAt 解析过期时间。带时区的 RFC 3339 为准；无时区的旧格式按服务器本地时间处理。
func parseExpiresAt(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		parsed, err = time.ParseInLocation("2006-01-02 15:04:05", value, time.Local)
	}
	if err != nil {
		return nil, errors.New("过期时间格式不正确")
	}
	if !parsed.After(time.Now()) {
		return nil, errors.New("过期时间必须晚于当前时间")
	}
	return &parsed, nil
}

// UpdateToken 更新令牌名称、状态、有效期、模型权限与配额，未提交的字段保持不变
// PATCH /admin/api/tokens/:id
func (h *TokensHandler) UpdateToken(c *gin.Context) {
	var id uint
	if _, err := fmt.Sscanf(c.Param("id"), "%d", &id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "访问令牌 ID 无效"})
		return
	}
	var req UpdateTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求内容格式不正确", "message": err.Error()})
		return
	}
	token, err := h.tokenRepo.FindByID(c.Request.Context(), id)
	if err != nil || token == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "访问令牌不存在"})
		return
	}

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if !h.checkName(c, name, id) {
			return
		}
		token.Name = name
	}
	if req.Status != nil {
		token.Status = *req.Status
	}
	if req.ExpiresAt != nil {
		expiresAt, err := parseExpiresAt(*req.ExpiresAt)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		token.ExpiresAt = expiresAt
	}
	if req.AllowedModels != nil {
		token.AllowedModels = sanitizeAllowedModels(*req.AllowedModels)
	}
	if req.Limits != nil {
		req.Limits.apply(token)
	}

	if err := h.tokenRepo.Update(c.Request.Context(), token); err != nil {
		h.logger.Error("更新令牌异常", slog.Int64("token_id", int64(id)), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新访问令牌失败"})
		return
	}
	if req.Limits != nil {
		h.quota.Invalidate(id)
	}
	h.logger.Info("访问令牌已更新", slog.Int64("token_id", int64(id)), slog.String("name", token.Name), slog.String("status", token.Status))
	c.JSON(http.StatusOK, gin.H{"message": "访问令牌已更新"})
}

// RegisterRoutes 注册路由
func (h *TokensHandler) RegisterRoutes(router *gin.RouterGroup) {
	tokens := router.Group("/tokens")
	{
		tokens.GET("", h.GetTokens)
		tokens.POST("", h.CreateToken)
		tokens.DELETE("/:id", h.DeleteToken)
		tokens.PATCH("/:id", h.UpdateToken)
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

// GetTokenUsage 令牌用量报表（按日趋势、按模型费用、最近错误）
// GET /admin/api/tokens/:id/usage?days=7
func (h *TokensHandler) GetTokenUsage(c *gin.Context) {
	var id uint
	if _, err := fmt.Sscanf(c.Param("id"), "%d", &id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "访问令牌 ID 无效"})
		return
	}
	days := 7
	if _, err := fmt.Sscanf(c.DefaultQuery("days", "7"), "%d", &days); err != nil || days < 1 || days > 90 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "days 必须在 1-90 之间"})
		return
	}
	token, err := h.tokenRepo.FindByID(c.Request.Context(), id)
	if err != nil || token == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "访问令牌不存在"})
		return
	}
	now := time.Now()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1))
	report, err := h.logRepo.BuildTokenUsageReport(c.Request.Context(), id, since)
	if err != nil {
		h.logger.Error("查询令牌用量异常", slog.Int64("token_id", int64(id)), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取令牌用量失败"})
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
