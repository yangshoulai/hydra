package admin

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"github.com/yangshoulai/hydra/internal/service/admin"
	configService "github.com/yangshoulai/hydra/internal/service/config"
	"github.com/yangshoulai/hydra/internal/service/modelcatalog"
)

// ModelHandler 统一模型与模型库处理器
type ModelHandler struct {
	modelService   *admin.ModelService
	catalogService *modelcatalog.Service
	catalogRepo    *repository.ModelCatalogRepository
	logger         *slog.Logger
}

// NewModelHandler 创建统一模型处理器
func NewModelHandler(
	modelService *admin.ModelService,
	catalogService *modelcatalog.Service,
	catalogRepo *repository.ModelCatalogRepository,
	logger *slog.Logger,
) *ModelHandler {
	return &ModelHandler{
		modelService:   modelService,
		catalogService: catalogService,
		catalogRepo:    catalogRepo,
		logger:         logger,
	}
}

func parseModelID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid model id"})
		return 0, false
	}
	return uint(id), true
}

// writeModelError 将模型服务错误映射为 HTTP 响应
func (h *ModelHandler) writeModelError(c *gin.Context, err error, action string) {
	switch {
	case errors.Is(err, admin.ErrModelNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "模型不存在"})
	case errors.Is(err, admin.ErrModelNameExists):
		c.JSON(http.StatusConflict, gin.H{"error": "模型名称已存在"})
	case errors.Is(err, admin.ErrModelInUse):
		message := "模型仍被渠道使用，请先在渠道中移除该模型"
		var inUse *admin.ModelInUseError
		if errors.As(err, &inUse) && len(inUse.Channels) > 0 {
			message = "模型仍被渠道「" + strings.Join(inUse.Channels, "」「") + "」使用（含已停用的配置），请先在渠道中移除该模型"
		}
		c.JSON(http.StatusConflict, gin.H{"error": message})
	case errors.Is(err, admin.ErrCatalogEntryMissing):
		c.JSON(http.StatusBadRequest, gin.H{"error": "关联的模型库条目不存在，请先同步模型库"})
	case errors.Is(err, admin.ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"error": "模型名称不能为空"})
	default:
		h.logger.Error(action+"异常", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": action + "失败"})
	}
}

// CreateModel 创建统一模型
func (h *ModelHandler) CreateModel(c *gin.Context) {
	var req admin.SaveModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request format"})
		return
	}
	model, err := h.modelService.Create(c.Request.Context(), req)
	if err != nil {
		h.writeModelError(c, err, "创建模型")
		return
	}
	c.JSON(http.StatusCreated, model)
}

// UpdateModel 更新统一模型
func (h *ModelHandler) UpdateModel(c *gin.Context) {
	id, ok := parseModelID(c)
	if !ok {
		return
	}
	var req admin.SaveModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request format"})
		return
	}
	model, err := h.modelService.Update(c.Request.Context(), id, req)
	if err != nil {
		h.writeModelError(c, err, "更新模型")
		return
	}
	c.JSON(http.StatusOK, model)
}

// DeleteModel 删除统一模型
func (h *ModelHandler) DeleteModel(c *gin.Context) {
	id, ok := parseModelID(c)
	if !ok {
		return
	}
	if err := h.modelService.Delete(c.Request.Context(), id); err != nil {
		h.writeModelError(c, err, "删除模型")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "model deleted successfully"})
}

// ListModels 分页查询统一模型
func (h *ModelHandler) ListModels(c *gin.Context) {
	var req admin.ModelListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request parameters"})
		return
	}
	result, err := h.modelService.ListWithFilter(c.Request.Context(), req)
	if err != nil {
		h.writeModelError(c, err, "查询模型列表")
		return
	}
	c.JSON(http.StatusOK, result)
}

// GetModel 获取单个统一模型
func (h *ModelHandler) GetModel(c *gin.Context) {
	id, ok := parseModelID(c)
	if !ok {
		return
	}
	model, err := h.modelService.FindByID(c.Request.Context(), id)
	if err != nil {
		h.writeModelError(c, err, "查询模型")
		return
	}
	if model == nil {
		h.writeModelError(c, admin.ErrModelNotFound, "查询模型")
		return
	}
	c.JSON(http.StatusOK, model)
}

// ModelStats 统一模型概览
func (h *ModelHandler) ModelStats(c *gin.Context) {
	stats, err := h.modelService.Stats(c.Request.Context())
	if err != nil {
		h.writeModelError(c, err, "统计模型")
		return
	}
	c.JSON(http.StatusOK, stats)
}

// ListVendors 厂商列表（模型库厂商 + 统一模型使用的厂商）
func (h *ModelHandler) ListVendors(c *gin.Context) {
	vendors, err := h.modelService.Vendors(c.Request.Context())
	if err != nil {
		h.writeModelError(c, err, "查询厂商")
		return
	}
	c.JSON(http.StatusOK, vendors)
}

type importModelsRequest struct {
	CatalogIDs []string `json:"catalog_ids" binding:"required,min=1,max=500,dive,min=1,max=200"`
	AutoSync   *bool    `json:"auto_sync"`
}

// ImportModels 从模型库导入统一模型
func (h *ModelHandler) ImportModels(c *gin.Context) {
	var req importModelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要导入的模型"})
		return
	}
	result, err := h.modelService.ImportFromCatalog(c.Request.Context(), req.CatalogIDs, req.AutoSync == nil || *req.AutoSync)
	if err != nil {
		h.writeModelError(c, err, "导入模型")
		return
	}
	c.JSON(http.StatusOK, result)
}

type catalogListQuery struct {
	Page              int    `form:"page" binding:"omitempty,min=1"`
	PageSize          int    `form:"page_size" binding:"omitempty,min=1,max=200"`
	Keyword           string `form:"keyword" binding:"omitempty,max=100"`
	Vendor            string `form:"vendor" binding:"omitempty,max=64"`
	Capability        string `form:"capability" binding:"omitempty,max=40"`
	IncludeDeprecated bool   `form:"include_deprecated"`
}

type catalogListItem struct {
	models.ModelCatalogEntry
	Imported bool `json:"imported"`
}

// ListCatalog 分页查询模型库
func (h *ModelHandler) ListCatalog(c *gin.Context) {
	var query catalogListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request parameters"})
		return
	}
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.PageSize <= 0 {
		query.PageSize = 20
	}
	ctx := c.Request.Context()
	entries, total, err := h.catalogRepo.List(ctx, (query.Page-1)*query.PageSize, query.PageSize, repository.CatalogFilter{
		Keyword:           query.Keyword,
		Vendor:            query.Vendor,
		Capability:        query.Capability,
		IncludeDeprecated: query.IncludeDeprecated,
	})
	if err != nil {
		h.writeModelError(c, err, "查询模型库")
		return
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.ModelID)
	}
	existing, err := h.modelService.ExistingNames(ctx, names)
	if err != nil {
		h.writeModelError(c, err, "查询模型库")
		return
	}
	items := make([]catalogListItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, catalogListItem{ModelCatalogEntry: entry, Imported: existing[strings.ToLower(entry.ModelID)]})
	}
	c.JSON(http.StatusOK, gin.H{"total": total, "page": query.Page, "page_size": query.PageSize, "items": items})
}

// CatalogStatus 模型库同步状态
func (h *ModelHandler) CatalogStatus(c *gin.Context) {
	status, err := h.catalogService.Status(c.Request.Context())
	if err != nil {
		h.writeModelError(c, err, "查询模型库状态")
		return
	}
	c.JSON(http.StatusOK, status)
}

// SyncCatalog 立即同步模型库
func (h *ModelHandler) SyncCatalog(c *gin.Context) {
	result, err := h.catalogService.Sync(c.Request.Context(), "manual")
	if err != nil {
		if errors.Is(err, modelcatalog.ErrSyncRunning) {
			c.JSON(http.StatusConflict, gin.H{"error": "模型库正在同步，请稍后再试"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

// UpdateCatalogSettings 保存模型库同步设置
func (h *ModelHandler) UpdateCatalogSettings(c *gin.Context) {
	var req modelcatalog.Settings
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request format"})
		return
	}
	if err := h.catalogService.UpdateSettings(c.Request.Context(), req); err != nil {
		var validationErr *configService.SettingValidationError
		if errors.As(err, &validationErr) {
			c.JSON(http.StatusBadRequest, gin.H{"error": validationErr.Error()})
			return
		}
		h.writeModelError(c, err, "保存模型库设置")
		return
	}
	h.CatalogStatus(c)
}

// RegisterRoutes 注册路由
func (h *ModelHandler) RegisterRoutes(r *gin.RouterGroup) {
	modelGroup := r.Group("/models")
	{
		modelGroup.GET("", h.ListModels)
		modelGroup.GET("/stats", h.ModelStats)
		modelGroup.GET("/vendors", h.ListVendors)
		modelGroup.POST("/import", h.ImportModels)
		modelGroup.GET("/:id", h.GetModel)
		modelGroup.POST("", h.CreateModel)
		modelGroup.PUT("/:id", h.UpdateModel)
		modelGroup.DELETE("/:id", h.DeleteModel)
	}
	catalogGroup := r.Group("/model-catalog")
	{
		catalogGroup.GET("", h.ListCatalog)
		catalogGroup.GET("/status", h.CatalogStatus)
		catalogGroup.POST("/sync", h.SyncCatalog)
		catalogGroup.PUT("/settings", h.UpdateCatalogSettings)
	}
}
