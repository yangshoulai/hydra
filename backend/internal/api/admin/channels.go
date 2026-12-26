package admin

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"github.com/yangshoulai/hydra/internal/service/circuit"
	"github.com/yangshoulai/hydra/internal/service/config"
	"gorm.io/gorm"
)

// ChannelHandler 渠道管理处理器
type ChannelHandler struct {
	channelRepo     *repository.ChannelRepository
	modelConfigRepo *repository.ChannelModelConfigRepository
	channelKeyRepo  *repository.ChannelKeyRepository
	db              *gorm.DB
	logger          *slog.Logger
	circuitManager  *circuit.CircuitManager
	settings        *config.SettingService
}

// NewChannelHandler 创建渠道处理器
func NewChannelHandler(
	channelRepo *repository.ChannelRepository,
	modelConfigRepo *repository.ChannelModelConfigRepository,
	channelKeyRepo *repository.ChannelKeyRepository,
	db *gorm.DB,
	logger *slog.Logger,
	circuitManager *circuit.CircuitManager,
	settings *config.SettingService,
) *ChannelHandler {
	return &ChannelHandler{
		channelRepo:     channelRepo,
		modelConfigRepo: modelConfigRepo,
		channelKeyRepo:  channelKeyRepo,
		db:              db,
		logger:          logger,
		circuitManager:  circuitManager,
		settings:        settings,
	}
}

// ChannelListRequest 渠道列表请求
type ChannelListRequest struct {
	Page      int    `form:"page" binding:"omitempty,min=1"`
	PageSize  int    `form:"page_size" binding:"omitempty,min=1,max=1000"`
	Name      string `form:"name" binding:"omitempty,max=100"`                        // 名称过滤
	BaseURL   string `form:"base_url" binding:"omitempty,max=500"`                    // Base URL 过滤
	Status    string `form:"status" binding:"omitempty,oneof=active inactive"`        // 状态过滤
	SortBy    string `form:"sort_by" binding:"omitempty,oneof=id name weight status"` // 排序字段
	SortOrder string `form:"sort_order" binding:"omitempty,oneof=asc desc"`           // 排序方向
}

// ChannelListResponse 渠道列表响应
type ChannelListResponse struct {
	Total    int64                   `json:"total"`
	Page     int                     `json:"page"`
	PageSize int                     `json:"page_size"`
	Items    []ChannelWithModelCount `json:"items"`
}

// ChannelWithModelCount 带模型数量的渠道信息
type ChannelWithModelCount struct {
	*models.Channel
	ModelCount int                                `json:"model_count"`
	ModelStats *repository.ModelConfigStatusCount `json:"model_stats"`
	KeyStats   *repository.ChannelKeyStatusCount  `json:"key_stats"`
}

// CreateChannelRequest 创建渠道请求
type CreateChannelRequest struct {
	Name        string `json:"name" binding:"required,max=100"`
	BaseURL     string `json:"base_url" binding:"required,url,max=500"`
	UseProxy    bool   `json:"use_proxy"`
	Weight      int    `json:"weight" binding:"omitempty,min=1,max=1000"`
	Status      string `json:"status" binding:"omitempty,oneof=active inactive"`
	Description string `json:"description" binding:"omitempty,max=500"`
	// Keys 随渠道一起创建的密钥，与渠道在同一事务内写入
	Keys []string `json:"keys" binding:"omitempty,max=100,dive,max=500"`

	ProxyHeaderProfileID json.RawMessage   `json:"proxy_header_profile_id"`
	BodyRules            []models.BodyRule `json:"body_rules"`
	BalanceProvider      string            `json:"balance_provider"`
	BalanceThreshold     *float64          `json:"balance_threshold"`
	BalanceAutoDisable   bool              `json:"balance_auto_disable"`
}

// UpdateChannelRequest 更新渠道请求
type UpdateChannelRequest struct {
	Name     string `json:"name" binding:"omitempty,max=100"`
	BaseURL  string `json:"base_url" binding:"omitempty,url,max=500"`
	UseProxy *bool  `json:"use_proxy"`
	Weight   int    `json:"weight" binding:"omitempty,min=1,max=1000"`
	Status   string `json:"status" binding:"omitempty,oneof=active inactive"`
	// Description 未传时保持原值，空串表示清空
	Description *string `json:"description" binding:"omitempty,max=500"`

	ProxyHeaderProfileID json.RawMessage    `json:"proxy_header_profile_id"`
	BodyRules            *[]models.BodyRule `json:"body_rules"`
	BalanceProvider      *string            `json:"balance_provider"`
	BalanceThreshold     *float64           `json:"balance_threshold"`
	BalanceAutoDisable   *bool              `json:"balance_auto_disable"`
	// ClearBalanceThreshold 为 true 时清空余额告警阈值（BalanceThreshold 为空无法区分“不修改”）
	ClearBalanceThreshold bool `json:"clear_balance_threshold"`
}

// ListChannels 获取渠道列表(分页)
// @Summary 获取渠道列表
// @Description 分页获取所有渠道
// @Tags 渠道管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param page query int false "页码" default(1)
// @Param page_size query int false "每页数量" default(20)
// @Success 200 {object} ChannelListResponse
// @Failure 400 {object} map[string]any
// @Router /admin/api/channels [get]
func (h *ChannelHandler) ListChannels(c *gin.Context) {
	var req ChannelListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		h.logger.Warn("无效的渠道列表请求",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "请求参数无效",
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
	filter := &repository.ChannelFilter{
		Name:    req.Name,
		BaseURL: req.BaseURL,
		Status:  req.Status,
	}

	// 构建排序选项
	var sortOpts *repository.ChannelSortOptions
	if req.SortBy != "" {
		sortOpts = &repository.ChannelSortOptions{
			Field:     req.SortBy,
			Direction: req.SortOrder,
		}
		if sortOpts.Direction == "" {
			sortOpts.Direction = "asc" // 默认升序
		}
	}

	// 查询渠道列表
	channels, total, err := h.channelRepo.ListWithFilter(c.Request.Context(), offset, req.PageSize, filter, sortOpts)
	if err != nil {
		h.logger.Error("查询渠道列表失败",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "查询渠道列表失败",
		})
		return
	}

	// 查询每个渠道的模型配置数量和密钥统计
	result := make([]ChannelWithModelCount, 0, len(channels))
	for _, channel := range channels {
		// 查询该渠道的模型配置统计
		modelStats, err := h.modelConfigRepo.CountByChannelIDAndStatus(c.Request.Context(), channel.ID)
		if err != nil {
			h.logger.Warn("查询渠道模型统计失败",
				slog.Uint64("channel_id", uint64(channel.ID)),
				slog.String("error", err.Error()),
			)
			modelStats = &repository.ModelConfigStatusCount{}
		}
		modelCount := int(modelStats.Active + modelStats.Inactive)

		// 查询该渠道的密钥统计
		keyStats, err := h.channelKeyRepo.CountByChannelIDAndStatus(c.Request.Context(), channel.ID)
		if err != nil {
			h.logger.Warn("查询渠道密钥统计失败",
				slog.Uint64("channel_id", uint64(channel.ID)),
				slog.String("error", err.Error()),
			)
			keyStats = &repository.ChannelKeyStatusCount{}
		}

		result = append(result, ChannelWithModelCount{
			Channel:    channel,
			ModelCount: modelCount,
			ModelStats: modelStats,
			KeyStats:   keyStats,
		})
	}

	c.JSON(http.StatusOK, ChannelListResponse{
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
		Items:    result,
	})
}

// 未传字段时保留原配置。null 关闭补充，"" 使用测试 UA，其余值引用系统档案。
func (h *ChannelHandler) applyHeaderProfile(c *gin.Context, channel *models.Channel, raw json.RawMessage) bool {
	if raw == nil {
		return true
	}
	var id *string
	if err := json.Unmarshal(raw, &id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求头档案 ID 格式无效"})
		return false
	}
	if id != nil && *id != "" {
		if _, ok := h.settings.GetModelTestClientHeaderProfile(c.Request.Context(), *id); !ok || strings.TrimSpace(*id) != *id {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请求头档案不存在，请重新选择"})
			return false
		}
	}
	channel.ProxyHeaderProfileID = id
	channel.ProxyDefaultHeaders = nil
	return true
}

// CreateChannel 创建渠道
// @Summary 创建渠道
// @Description 创建新的渠道
// @Tags 渠道管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body CreateChannelRequest true "创建渠道请求"
// @Success 201 {object} models.Channel
// @Failure 400 {object} map[string]any
// @Router /admin/api/channels [post]
func (h *ChannelHandler) CreateChannel(c *gin.Context) {
	var req CreateChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logger.Warn("无效的创建渠道请求",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "请求内容格式不正确",
		})
		return
	}

	// 创建渠道对象
	name, baseURL := strings.TrimSpace(req.Name), normalizeBaseURL(req.BaseURL)
	if name == "" || !validBaseURL(baseURL) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写渠道名称，并使用 http(s):// 开头的接口地址"})
		return
	}
	channel := &models.Channel{
		Name:        name,
		BaseURL:     baseURL,
		UseProxy:    req.UseProxy,
		Weight:      req.Weight,
		Status:      req.Status,
		Description: req.Description,
	}
	if !h.applyHeaderProfile(c, channel, req.ProxyHeaderProfileID) {
		return
	}
	rules, err := models.ValidateBodyRules(req.BodyRules)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	channel.BodyRules = rules
	if !validBalanceProvider(req.BalanceProvider) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的余额查询方式"})
		return
	}
	channel.BalanceProvider = req.BalanceProvider
	channel.BalanceThreshold = req.BalanceThreshold
	channel.BalanceAutoDisable = req.BalanceAutoDisable

	// 设置默认值
	if channel.Weight == 0 {
		channel.Weight = 100
	}
	if channel.Status == "" {
		channel.Status = "active"
	}

	for _, value := range normalizeKeys(req.Keys) {
		channel.ChannelKeys = append(channel.ChannelKeys, models.ChannelKey{ChannelKeyValue: value, Status: "active"})
	}

	// 渠道与密钥由 GORM 在同一事务内写入
	if err := h.channelRepo.Create(c.Request.Context(), channel); err != nil {
		if isDuplicateError(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "渠道名称已存在"})
			return
		}
		h.logger.Error("创建渠道失败",
			slog.String("name", req.Name),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "创建渠道失败",
		})
		return
	}

	h.logger.Info("渠道已创建",
		slog.Uint64("channel_id", uint64(channel.ID)),
		slog.String("name", channel.Name),
	)

	c.JSON(http.StatusCreated, channel)
}

// GetChannel 获取渠道详情
// @Summary 获取渠道详情
// @Description 根据ID获取渠道详细信息
// @Tags 渠道管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "渠道ID"
// @Success 200 {object} models.Channel
// @Failure 404 {object} map[string]any
// @Router /admin/api/channels/{id} [get]
func (h *ChannelHandler) GetChannel(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "渠道 ID 无效",
		})
		return
	}

	channel, err := h.channelRepo.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		h.logger.Error("获取渠道失败",
			slog.Uint64("channel_id", id),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "查询渠道失败",
		})
		return
	}

	if channel == nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "渠道不存在",
		})
		return
	}

	c.JSON(http.StatusOK, channel)
}

// UpdateChannel 更新渠道
// @Summary 更新渠道
// @Description 更新渠道信息
// @Tags 渠道管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "渠道ID"
// @Param request body UpdateChannelRequest true "更新渠道请求"
// @Success 200 {object} models.Channel
// @Failure 400 {object} map[string]any
// @Failure 404 {object} map[string]any
// @Router /admin/api/channels/{id} [put]
func (h *ChannelHandler) UpdateChannel(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "渠道 ID 无效",
		})
		return
	}

	var req UpdateChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logger.Warn("无效的更新渠道请求",
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "请求内容格式不正确",
		})
		return
	}

	// 查询现有渠道
	channel, err := h.channelRepo.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		h.logger.Error("查找渠道失败",
			slog.Uint64("channel_id", id),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "查询渠道失败",
		})
		return
	}

	if channel == nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "渠道不存在",
		})
		return
	}

	if !h.applyHeaderProfile(c, channel, req.ProxyHeaderProfileID) {
		return
	}

	// 更新字段
	oldStatus := channel.Status
	if name := strings.TrimSpace(req.Name); name != "" {
		channel.Name = name
	}
	if req.BaseURL != "" {
		baseURL := normalizeBaseURL(req.BaseURL)
		if !validBaseURL(baseURL) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "接口地址必须以 http:// 或 https:// 开头"})
			return
		}
		channel.BaseURL = baseURL
	}
	if req.UseProxy != nil {
		channel.UseProxy = *req.UseProxy
	}
	if req.Weight > 0 {
		channel.Weight = req.Weight
	}
	if req.Status != "" {
		channel.Status = req.Status
	}
	if req.Description != nil {
		channel.Description = strings.TrimSpace(*req.Description)
	}
	if req.BodyRules != nil {
		rules, err := models.ValidateBodyRules(*req.BodyRules)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		channel.BodyRules = rules
	}
	if req.BalanceProvider != nil {
		if !validBalanceProvider(*req.BalanceProvider) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的余额查询方式"})
			return
		}
		channel.BalanceProvider = *req.BalanceProvider
	}
	if req.BalanceThreshold != nil {
		channel.BalanceThreshold = req.BalanceThreshold
	} else if req.ClearBalanceThreshold {
		channel.BalanceThreshold = nil
	}
	if req.BalanceAutoDisable != nil {
		channel.BalanceAutoDisable = *req.BalanceAutoDisable
	}

	// 保存更新
	if err := h.channelRepo.Update(c.Request.Context(), channel); err != nil {
		if isDuplicateError(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "渠道名称已存在"})
			return
		}
		h.logger.Error("更新渠道失败",
			slog.Uint64("channel_id", id),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "更新渠道失败",
		})
		return
	}

	// 如果渠道被停用，清理所有相关熔断器
	if oldStatus == "active" && channel.Status == "inactive" {
		h.circuitManager.RemoveChannelBreakers(channel)
		h.logger.Info("渠道已停用，已清理熔断器",
			slog.Uint64("channel_id", id),
			slog.String("name", channel.Name),
		)
	}

	h.logger.Info("渠道已更新",
		slog.Uint64("channel_id", uint64(channel.ID)),
		slog.String("name", channel.Name),
	)

	c.JSON(http.StatusOK, channel)
}

// DeleteChannel 删除渠道
// @Summary 删除渠道
// @Description 删除指定的渠道
// @Tags 渠道管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "渠道ID"
// @Success 200 {object} map[string]any
// @Failure 400 {object} map[string]any
// @Failure 404 {object} map[string]any
// @Router /admin/api/channels/{id} [delete]
func (h *ChannelHandler) DeleteChannel(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "渠道 ID 无效",
		})
		return
	}

	// 先检查渠道是否存在
	channel, err := h.channelRepo.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		h.logger.Error("查找渠道失败",
			slog.Uint64("channel_id", id),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "查询渠道失败",
		})
		return
	}

	if channel == nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "渠道不存在",
		})
		return
	}

	// 执行删除
	if err := h.channelRepo.Delete(c.Request.Context(), uint(id)); err != nil {
		h.logger.Error("删除渠道失败",
			slog.Uint64("channel_id", id),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "删除渠道失败",
		})
		return
	}

	// 清理熔断器缓存（使用删除前加载的密钥与模型配置）
	h.circuitManager.RemoveChannelBreakers(channel)

	h.logger.Info("渠道已删除", slog.Uint64("channel_id", id), slog.String("name", channel.Name))

	c.JSON(http.StatusOK, gin.H{"message": "渠道已删除"})
}

// GetChannelsByModel 获取模型关联的渠道列表
func (h *ChannelHandler) GetChannelsByModel(c *gin.Context) {
	modelID := c.Param("id")
	if modelID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "缺少模型 ID",
		})
		return
	}

	id, err := strconv.ParseUint(modelID, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "模型 ID 无效",
		})
		return
	}

	// 查询模型信息获取模型名称
	var model models.Model
	if err := h.db.WithContext(c.Request.Context()).First(&model, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "模型不存在",
			})
			return
		}
		h.logger.Error("查找模型失败",
			slog.Uint64("model_id", id),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "查询模型失败",
		})
		return
	}

	// 查询渠道模型配置
	configs, err := h.modelConfigRepo.FindByModelNameWithChannel(c.Request.Context(), model.Name)
	if err != nil {
		h.logger.Error("查找渠道模型配置失败",
			slog.String("model_name", model.Name),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "查询渠道模型配置失败",
		})
		return
	}

	// 构建响应
	type ChannelModelInfo struct {
		ConfigID      uint     `json:"config_id"`
		ConfigStatus  string   `json:"config_status"`
		Weight        int      `json:"weight"`
		Priority      int      `json:"priority"`
		ChannelID     uint     `json:"channel_id"`
		ChannelName   string   `json:"channel_name"`
		ChannelStatus string   `json:"channel_status"`
		ChannelModel  string   `json:"channel_model"`
		EndpointTypes []string `json:"endpoint_types"`
	}

	result := make([]ChannelModelInfo, 0, len(configs))
	for _, config := range configs {
		if config.Channel != nil {
			result = append(result, ChannelModelInfo{
				ConfigID:      config.ID,
				ConfigStatus:  config.Status,
				Weight:        config.Weight,
				Priority:      config.Priority,
				ChannelID:     config.ChannelID,
				ChannelName:   config.Channel.Name,
				ChannelStatus: config.Channel.Status,
				ChannelModel:  config.ChannelModel,
				EndpointTypes: config.EndpointTypes,
			})
		}
	}

	c.JSON(http.StatusOK, result)
}

// RegisterRoutes 注册渠道管理路由
func (h *ChannelHandler) RegisterRoutes(r *gin.RouterGroup) {
	channels := r.Group("/channels")
	{
		channels.GET("", h.ListChannels)
		channels.POST("", h.CreateChannel)
		channels.GET("/:id", h.GetChannel)
		channels.PUT("/:id", h.UpdateChannel)
		channels.DELETE("/:id", h.DeleteChannel)
	}

	// 模型相关路由
	r.GET("/models/:id/channels", h.GetChannelsByModel)
}

func validBalanceProvider(provider string) bool {
	if provider == "" {
		return true
	}
	for _, item := range models.SupportedBalanceProviders {
		if item == provider {
			return true
		}
	}
	return false
}

// normalizeBaseURL 去除首尾空白与结尾斜杠
func normalizeBaseURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func validBaseURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}
