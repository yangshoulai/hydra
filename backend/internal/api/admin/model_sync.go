package admin

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/middleware"
	"github.com/yangshoulai/hydra/internal/service/modelsync"
	"github.com/yangshoulai/hydra/internal/service/modeltest"
)

// ModelSyncHandler 渠道模型同步与测试处理器
type ModelSyncHandler struct {
	syncService *modelsync.SyncService
	testService *modeltest.Service
	logger      *slog.Logger
}

// NewModelSyncHandler 创建渠道模型同步与测试处理器
func NewModelSyncHandler(
	syncService *modelsync.SyncService,
	testService *modeltest.Service,
	logger *slog.Logger,
) *ModelSyncHandler {
	return &ModelSyncHandler{
		syncService: syncService,
		testService: testService,
		logger:      logger,
	}
}

// SyncChannelModels 同步渠道模型
// @Summary 同步渠道模型
// @Description 调用上游 /v1/models 接口，计算模型差异
// @Tags 模型管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "渠道ID"
// @Success 200 {object} modelsync.SyncResult
// @Failure 400 {object} map[string]any
// @Failure 404 {object} map[string]any
// @Failure 500 {object} map[string]any
// @Router /admin/api/channels/{id}/sync-models [post]
func (h *ModelSyncHandler) SyncChannelModels(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		h.logger.Warn("非法的渠道 ID",
			slog.String("id", idStr),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid channel id",
		})
		return
	}

	channel, err := h.syncService.GetChannel(c.Request.Context(), uint(id))
	if err != nil {
		h.logger.Error("查询渠道异常",
			slog.Uint64("channel_id", uint64(id)),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to get channel",
		})
		return
	}

	if channel == nil {
		h.logger.Error("渠道不存在",
			slog.Uint64("channel_id", id),
		)
		c.JSON(http.StatusNotFound, gin.H{
			"error": "channel not found",
		})
		return
	}

	// 执行同步
	result, err := h.syncService.SyncChannelModels(c.Request.Context(), channel)
	if err != nil {
		h.logger.Error("同步渠道模型异常",
			slog.Uint64("channel_id", id),
			slog.String("channel_name", channel.Name),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to sync models: " + err.Error(),
		})
		return
	}

	h.logger.Info("渠道模型同步查询完成",
		slog.Uint64("channel_id", id),
		slog.String("channel_name", channel.Name),
		slog.Int("upstream_count", result.Diff.TotalUpstreamModels),
		slog.Int("added", result.Diff.AddedCount),
		slog.Int("removed", result.Diff.RemovedCount),
	)
	c.JSON(http.StatusOK, result)
}

// RegisterRoutes 注册模型同步路由
func (h *ModelSyncHandler) RegisterRoutes(r *gin.RouterGroup) {
	r.POST("/channels/:id/sync-models", h.SyncChannelModels)
	r.POST("/channels/:id/apply-sync", h.ApplyChannelSync)
	r.POST("/channels/:id/test-model", h.TestModel)
}

// TestModel 测试单个模型
// @Summary 测试单个模型
// @Description 测试渠道的某个模型是否可用（非流式失败时回退流式）
// @Tags 模型管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "渠道ID"
// @Param request body modeltest.Request true "测试模型请求"
// @Success 200 {object} modeltest.Response
// @Failure 400 {object} map[string]any
// @Failure 404 {object} map[string]any
// @Failure 500 {object} map[string]any
// @Router /admin/api/channels/{id}/test-model [post]
func (h *ModelSyncHandler) TestModel(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid channel id"})
		return
	}

	var req modeltest.Request
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logger.Warn("invalid test model request", slog.String("error", err.Error()))
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request format"})
		return
	}

	result, err := h.testService.Test(c.Request.Context(), middleware.GetTraceID(c), uint(id), req)
	if err != nil {
		var inputErr *modeltest.InputError
		switch {
		case errors.Is(err, modeltest.ErrChannelNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "channel not found"})
		case errors.As(err, &inputErr):
			c.JSON(http.StatusBadRequest, gin.H{"error": inputErr.Message})
		default:
			h.logger.Error("测试渠道模型异常",
				slog.Uint64("channel_id", id),
				slog.String("channel_model", req.ChannelModel),
				slog.String("endpoint_type", req.EndpointType),
				slog.String("error", err.Error()),
			)
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(http.StatusOK, result)
}
