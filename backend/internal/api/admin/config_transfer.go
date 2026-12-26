package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/app"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"gorm.io/gorm"
)

// ConfigTransferHandler 渠道克隆、批量操作与配置包导入导出
type ConfigTransferHandler struct {
	components *app.Components
	logger     *slog.Logger
}

// NewConfigTransferHandler 创建处理器
func NewConfigTransferHandler(components *app.Components) *ConfigTransferHandler {
	return &ConfigTransferHandler{components: components, logger: components.Logger}
}

// RegisterRoutes 注册路由
func (h *ConfigTransferHandler) RegisterRoutes(r *gin.RouterGroup) {
	r.POST("/channels/:id/clone", h.CloneChannel)
	r.POST("/channels/batch", h.BatchChannels)
	r.POST("/channel-keys/batch-delete", h.BatchDeleteKeys)
	r.GET("/system/config-bundle", h.ExportBundle)
	r.POST("/system/config-bundle", h.ImportBundle)
}

type cloneChannelRequest struct {
	Name string `json:"name" binding:"required,max=100"`
}

// CloneChannel 复制渠道及模型配置（不含密钥），新渠道默认停用
// POST /admin/api/channels/:id/clone
func (h *ConfigTransferHandler) CloneChannel(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "非法的渠道ID"})
		return
	}
	var req cloneChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入新渠道名称"})
		return
	}
	name := strings.TrimSpace(req.Name)
	if existing, _ := h.components.Repos.ChannelRepo.FindByName(c.Request.Context(), name); existing != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "渠道名称已存在"})
		return
	}
	channel, err := h.components.Repos.ConfigTransferRepo.CloneChannel(c.Request.Context(), uint(id), name)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "渠道不存在"})
			return
		}
		h.logger.Error("克隆渠道失败", slog.Uint64("channel_id", id), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "克隆渠道失败"})
		return
	}
	h.logger.Info("渠道已克隆", slog.Uint64("source_id", id), slog.Uint64("new_id", uint64(channel.ID)))
	c.JSON(http.StatusCreated, gin.H{"data": channel})
}

type batchChannelsRequest struct {
	IDs    []uint `json:"ids" binding:"required,min=1,max=500,dive,gt=0"`
	Action string `json:"action" binding:"required,oneof=enable disable set_weight"`
	Weight int    `json:"weight" binding:"omitempty,min=1,max=1000"`
}

// BatchChannels 批量启用/停用/设置权重
// POST /admin/api/channels/batch
func (h *ConfigTransferHandler) BatchChannels(c *gin.Context) {
	var req batchChannelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误", "message": err.Error()})
		return
	}
	updates := map[string]any{}
	switch req.Action {
	case "enable":
		updates["status"] = "active"
	case "disable":
		updates["status"] = "inactive"
	case "set_weight":
		if req.Weight <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "权重必须在 1-1000 之间"})
			return
		}
		updates["weight"] = req.Weight
	}
	if err := h.components.Repos.ChannelRepo.BatchUpdate(c.Request.Context(), req.IDs, updates); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "部分渠道不存在，未做任何修改"})
			return
		}
		h.logger.Error("批量更新渠道失败", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "批量更新渠道失败"})
		return
	}
	// 熔断器等内存状态只在事务提交后清理
	if req.Action == "disable" {
		for _, id := range req.IDs {
			if channel, err := h.components.Repos.ChannelRepo.FindByID(c.Request.Context(), id); err == nil {
				h.components.Services.CircuitManager.RemoveChannelBreakers(channel)
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("已更新 %d 个渠道", len(req.IDs))})
}

type batchDeleteKeysRequest struct {
	IDs []uint `json:"ids" binding:"required,min=1,max=1000,dive,gt=0"`
}

// BatchDeleteKeys 批量删除密钥
// POST /admin/api/channel-keys/batch-delete
func (h *ConfigTransferHandler) BatchDeleteKeys(c *gin.Context) {
	var req batchDeleteKeysRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误"})
		return
	}
	if err := h.components.Repos.ChannelKeyRepo.DeleteByIDs(c.Request.Context(), req.IDs); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "部分密钥不存在，未做任何删除"})
			return
		}
		h.logger.Error("批量删除密钥失败", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "批量删除密钥失败"})
		return
	}
	for _, id := range req.IDs {
		h.components.Services.CircuitManager.RemoveKeyBreaker(id)
	}
	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("已删除 %d 个密钥", len(req.IDs))})
}

// ExportBundle 导出渠道/模型/令牌配置包；secrets=true 时包含密钥与令牌值
// GET /admin/api/system/config-bundle?secrets=true
func (h *ConfigTransferHandler) ExportBundle(c *gin.Context) {
	includeSecrets := c.Query("secrets") == "true"
	bundle, err := h.components.Repos.ConfigTransferRepo.Export(c.Request.Context(), includeSecrets)
	if err != nil {
		h.logger.Error("导出配置包失败", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出配置包失败"})
		return
	}
	h.logger.Info("导出配置包", slog.Bool("include_secrets", includeSecrets), slog.Int("channels", len(bundle.Channels)))
	filename := fmt.Sprintf("hydra-config-%s.json", time.Now().Format("20060102-150405"))
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.JSON(http.StatusOK, bundle)
}

// ImportBundle 导入配置包（按名称合并，已存在的条目跳过）
// POST /admin/api/system/config-bundle
func (h *ConfigTransferHandler) ImportBundle(c *gin.Context) {
	var bundle repository.ConfigBundle
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 50<<20))
	if err := decoder.Decode(&bundle); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "配置包不是有效的 JSON"})
		return
	}
	report, err := h.components.Repos.ConfigTransferRepo.Import(c.Request.Context(), &bundle, models.HashToken, models.MaskToken)
	if err != nil {
		if errors.Is(err, repository.ErrImportInvalid) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		h.logger.Error("导入配置包失败", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导入配置包失败，未写入任何数据", "message": err.Error()})
		return
	}
	h.components.Repos.AccessTokenRepo.InvalidateCache()
	if h.components.Services.PriceBook != nil {
		h.components.Services.PriceBook.Invalidate()
	}
	h.logger.Info("导入配置包完成", slog.Int("channels", report.ChannelsCreated), slog.Int("models", report.ModelsCreated), slog.Int("tokens", report.TokensCreated))
	c.JSON(http.StatusOK, gin.H{"data": report})
}
