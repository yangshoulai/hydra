package admin

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	adminService "github.com/yangshoulai/hydra/internal/service/admin"
	"github.com/yangshoulai/hydra/internal/service/circuit"
)

// ChannelKeyHandler 渠道密钥管理处理器
type ChannelKeyHandler struct {
	channelKeyRepo *repository.ChannelKeyRepository
	channelRepo    *repository.ChannelRepository
	healthCheckSvc *adminService.HealthCheckService
	circuitManager *circuit.CircuitManager
	logger         *slog.Logger
}

// NewChannelKeyHandler 创建渠道密钥处理器
func NewChannelKeyHandler(
	channelKeyRepo *repository.ChannelKeyRepository,
	channelRepo *repository.ChannelRepository,
	healthCheckSvc *adminService.HealthCheckService,
	circuitManager *circuit.CircuitManager,
	logger *slog.Logger,
) *ChannelKeyHandler {
	return &ChannelKeyHandler{
		channelKeyRepo: channelKeyRepo,
		channelRepo:    channelRepo,
		healthCheckSvc: healthCheckSvc,
		circuitManager: circuitManager,
		logger:         logger,
	}
}

// CreateChannelKeysRequest 添加渠道密钥请求
type CreateChannelKeysRequest struct {
	ChannelID        uint     `json:"channel_id" binding:"required"`
	ChannelKeyValues []string `json:"channel_key_values" binding:"required,min=1,max=100,dive,max=500"`
	Remark           string   `json:"remark" binding:"omitempty,max=200"`
}

// CreateChannelKeysResponse 添加渠道密钥响应
type CreateChannelKeysResponse struct {
	SuccessCount int `json:"success_count"`
	SkippedCount int `json:"skipped_count"` // 渠道内已存在而跳过的数量
}

// normalizeKeys 去除首尾空白、空行与重复项，保持原有顺序
func normalizeKeys(values []string) []string {
	seen := make(map[string]bool, len(values))
	keys := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value == "" || seen[value] {
			continue
		}
		seen[value] = true
		keys = append(keys, value)
	}
	return keys
}

// CreateChannelKeys 添加一个或多个渠道密钥，已存在的跳过，其余在一个事务内写入
func (h *ChannelKeyHandler) CreateChannelKeys(c *gin.Context) {
	var req CreateChannelKeysRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求内容格式不正确"})
		return
	}
	values := normalizeKeys(req.ChannelKeyValues)
	if len(values) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写至少一个密钥"})
		return
	}

	channel, err := h.channelRepo.FindByID(c.Request.Context(), req.ChannelID)
	if err != nil {
		h.logger.Error("查询渠道异常", slog.Uint64("channel_id", uint64(req.ChannelID)), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询渠道失败"})
		return
	}
	if channel == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "渠道不存在"})
		return
	}
	existing := make(map[string]bool, len(channel.ChannelKeys))
	for _, key := range channel.ChannelKeys {
		existing[key.ChannelKeyValue] = true
	}
	keys := make([]models.ChannelKey, 0, len(values))
	for _, value := range values {
		if !existing[value] {
			keys = append(keys, models.ChannelKey{ChannelID: req.ChannelID, ChannelKeyValue: value, Status: "active", Remark: strings.TrimSpace(req.Remark)})
		}
	}
	if err := h.channelKeyRepo.CreateBatch(c.Request.Context(), keys); err != nil {
		h.logger.Error("创建渠道密钥异常", slog.Uint64("channel_id", uint64(req.ChannelID)), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "添加渠道密钥失败，未写入任何密钥"})
		return
	}
	h.logger.Info("渠道密钥已添加", slog.Uint64("channel_id", uint64(req.ChannelID)), slog.Int("created", len(keys)))
	c.JSON(http.StatusCreated, CreateChannelKeysResponse{SuccessCount: len(keys), SkippedCount: len(values) - len(keys)})
}

// DeleteChannelKey 删除渠道密钥
func (h *ChannelKeyHandler) DeleteChannelKey(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "非法的渠道密钥ID"})
		return
	}

	channelKey, err := h.channelKeyRepo.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		h.logger.Error("查询渠道密钥异常", slog.Uint64("channel_key_id", id), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询渠道密钥异常"})
		return
	}
	if channelKey == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "渠道密钥不存在"})
		return
	}

	if err := h.channelKeyRepo.Delete(c.Request.Context(), uint(id)); err != nil {
		h.logger.Error("渠道密钥删除异常", slog.Uint64("channel_key_id", id), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "渠道密钥删除异常"})
		return
	}

	h.circuitManager.RemoveKeyBreaker(uint(id))

	h.logger.Info("渠道密钥已删除",
		slog.Uint64("channel_key_id", id),
		slog.Uint64("channel_id", uint64(channelKey.ChannelID)),
	)
	c.JSON(http.StatusOK, gin.H{"message": "渠道密钥删除成功"})
}

// UpdateChannelKeyRequest 更新渠道密钥请求；未传的字段保持原值
type UpdateChannelKeyRequest struct {
	Status string  `json:"status" binding:"omitempty,oneof=active inactive"`
	Remark *string `json:"remark" binding:"omitempty,max=200"`
}

// UpdateChannelKey 修改渠道密钥的状态或备注；修改状态时清除其熔断记录
func (h *ChannelKeyHandler) UpdateChannelKey(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "非法的渠道密钥ID"})
		return
	}
	var req UpdateChannelKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求内容格式不正确"})
		return
	}

	channelKey, err := h.channelKeyRepo.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		h.logger.Error("查询渠道密钥异常", slog.Uint64("channel_key_id", id), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询渠道密钥异常"})
		return
	}
	if channelKey == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "渠道密钥不存在"})
		return
	}
	if req.Status != "" {
		channelKey.Status = req.Status
	}
	if req.Remark != nil {
		channelKey.Remark = strings.TrimSpace(*req.Remark)
	}
	if err := h.channelKeyRepo.Update(c.Request.Context(), channelKey); err != nil {
		h.logger.Error("更新渠道密钥异常", slog.Uint64("channel_key_id", id), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新渠道密钥失败"})
		return
	}
	if req.Status != "" {
		h.circuitManager.RemoveKeyBreaker(uint(id))
	}
	h.logger.Info("渠道密钥已更新", slog.Uint64("channel_key_id", id), slog.String("status", channelKey.Status))
	c.JSON(http.StatusOK, channelKey)
}

// TestChannelKeys 测试渠道所有渠道密钥的健康状态
func (h *ChannelKeyHandler) TestChannelKeys(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "非法的渠道ID"})
		return
	}

	result, err := h.healthCheckSvc.CheckChannelHealth(c.Request.Context(), uint(id))
	if err != nil {
		h.logger.Error("检查渠道密钥状态异常", slog.Uint64("channel_id", id), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "检查渠道密钥状态异常"})
		return
	}
	if result == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "渠道不存在"})
		return
	}

	h.logger.Info("渠道密钥检查完成",
		slog.Uint64("channel_id", id),
		slog.Int("total_channel_keys", result.TotalChannelKeys),
		slog.Int("healthy_channel_keys", result.HealthyChannelKeys),
	)
	c.JSON(http.StatusOK, result)
}

// TestSingleChannelKey 测试单个渠道密钥健康状态
func (h *ChannelKeyHandler) TestSingleChannelKey(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "非法的渠道密钥ID"})
		return
	}

	channelKey, err := h.channelKeyRepo.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		h.logger.Error("查询渠道密钥异常", slog.Uint64("channel_key_id", id), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询渠道密钥异常"})
		return
	}
	if channelKey == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "渠道密钥不存在"})
		return
	}

	channel, err := h.channelRepo.FindByID(c.Request.Context(), channelKey.ChannelID)
	if err != nil {
		h.logger.Error("查询渠道异常", slog.Uint64("channel_id", uint64(channelKey.ChannelID)), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询渠道异常"})
		return
	}
	if channel == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "渠道不存在"})
		return
	}

	result := h.healthCheckSvc.CheckSingleChannelKey(c.Request.Context(), channelKey, channel)
	h.logger.Info("渠道密钥检查完成", slog.Uint64("channel_key_id", id), slog.String("status", result.Status))
	c.JSON(http.StatusOK, result)
}

// RegisterRoutes 注册渠道密钥管理路由
func (h *ChannelKeyHandler) RegisterRoutes(r *gin.RouterGroup) {
	channelKeys := r.Group("/channel-keys")
	{
		channelKeys.POST("", h.CreateChannelKeys)
		channelKeys.DELETE("/:id", h.DeleteChannelKey)
		channelKeys.PATCH("/:id", h.UpdateChannelKey)
		channelKeys.POST("/:id/test", h.TestSingleChannelKey)
	}

	r.POST("/channels/:id/test-channel-keys", h.TestChannelKeys)
}
