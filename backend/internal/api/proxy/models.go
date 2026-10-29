package proxy

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/middleware"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/service/availability"
)

// ModelsHandler Models 列表处理器
type ModelsHandler struct {
	logger       *slog.Logger
	availability *availability.Service
}

// NewModelsHandler 创建 Models 处理器
func NewModelsHandler(logger *slog.Logger, availabilitySvc *availability.Service) *ModelsHandler {
	return &ModelsHandler{
		logger:       logger,
		availability: availabilitySvc,
	}
}

// ModelObject OpenAI Models API 返回的模型对象
type ModelObject struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

// ModelsResponse OpenAI Models API 响应结构
type ModelsResponse struct {
	Object string        `json:"object"`
	Data   []ModelObject `json:"data"`
}

// Handle 处理 GET /v1/models 请求
// 只返回当前实际可路由（有启用渠道、匹配分组的可用密钥且未熔断）且访问令牌有权使用的统一模型
func (h *ModelsHandler) Handle(c *gin.Context) {
	h.handleModelsByEndpointType(c, "")
}

func (h *ModelsHandler) handleModelsByEndpointType(c *gin.Context, endpointType string) {
	traceID := middleware.GetTraceID(c)
	ctx := c.Request.Context()

	h.logger.Debug("收到模型列表请求", slog.String("trace_id", traceID))

	modelList, err := h.availability.AvailableModels(ctx, endpointType)
	if err != nil {
		h.logger.Error("查询可用模型列表异常",
			slog.String("trace_id", traceID),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message":  "Failed to retrieve models",
				"type":     "internal_error",
				"trace_id": traceID,
			},
		})
		return
	}

	modelList = filterModelsByTokenScope(c, modelList)

	// 构建响应
	modelObjects := make([]ModelObject, 0, len(modelList))
	for _, model := range modelList {
		ownedBy := model.Vendor
		if ownedBy == "" {
			ownedBy = "hydra"
		}

		modelObjects = append(modelObjects, ModelObject{
			ID:      model.Name,
			Object:  "model",
			Created: model.CreatedAt.Unix(),
			OwnedBy: ownedBy,
		})
	}

	response := ModelsResponse{
		Object: "list",
		Data:   modelObjects,
	}

	h.logger.Info("模型列表请求完成",
		slog.String("trace_id", traceID),
		slog.Int("model_count", len(modelObjects)),
	)

	c.JSON(http.StatusOK, response)
}

// filterModelsByTokenScope 按访问令牌的模型白名单过滤；与请求期校验一致，权限信息缺失时不返回任何模型。
func filterModelsByTokenScope(c *gin.Context, modelList []models.Model) []models.Model {
	value, exists := c.Get("access_token_allowed_models")
	if !exists {
		return []models.Model{}
	}

	allowedModels, ok := value.([]string)
	if !ok {
		return []models.Model{}
	}
	if len(allowedModels) == 0 {
		return modelList
	}

	allowedSet := make(map[string]struct{}, len(allowedModels))
	for _, model := range allowedModels {
		allowedSet[model] = struct{}{}
	}

	filtered := make([]models.Model, 0, len(modelList))
	for _, model := range modelList {
		if _, ok := allowedSet[model.Name]; ok {
			filtered = append(filtered, model)
		}
	}
	return filtered
}
