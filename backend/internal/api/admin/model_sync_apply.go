package admin

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/service/modelsync"
)

// ApplyChannelSync 应用渠道模型同步
// @Summary 应用渠道模型同步
// @Description 在一个事务内批量删除、更新、添加模型配置；任一项不合法或写入失败时整体不生效
// @Tags 模型管理
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "渠道ID"
// @Param request body modelsync.ApplyRequest true "应用同步请求"
// @Success 200 {object} modelsync.ApplyResult
// @Failure 400 {object} map[string]any
// @Failure 404 {object} map[string]any
// @Failure 500 {object} map[string]any
// @Router /admin/api/channels/{id}/apply-sync [post]
func (h *ModelSyncHandler) ApplyChannelSync(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid channel id"})
		return
	}

	var req modelsync.ApplyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logger.Warn("非法的渠道模型配置更新请求", slog.String("error", err.Error()))
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request format"})
		return
	}

	result, err := h.syncService.ApplyChanges(c.Request.Context(), uint(id), req)
	if err != nil {
		var applyErr *modelsync.ApplyError
		switch {
		case errors.Is(err, modelsync.ErrChannelNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "channel not found"})
		case errors.As(err, &applyErr):
			c.JSON(http.StatusBadRequest, gin.H{"error": applyErr.Message})
		default:
			h.logger.Error("应用渠道模型同步异常", slog.Uint64("channel_id", id), slog.String("error", err.Error()))
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(http.StatusOK, result)
}
