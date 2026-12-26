package proxy

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/endpoint"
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

// Handle 处理 GET /v1/models
// 只返回当前实际可路由（有启用渠道、可用密钥且未熔断）且访问令牌有权使用的统一模型；
// 带 anthropic-version 请求头时按 Anthropic 的列表结构返回。
func (h *ModelsHandler) Handle(c *gin.Context) {
	modelList, ok := h.availableModels(c)
	if !ok {
		return
	}
	if endpoint.UsesAnthropicFormat(c.Request) {
		data := make([]gin.H, 0, len(modelList))
		for _, model := range modelList {
			data = append(data, anthropicModelObject(model))
		}
		var firstID, lastID any
		if len(modelList) > 0 {
			firstID, lastID = modelList[0].Name, modelList[len(modelList)-1].Name
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "has_more": false, "first_id": firstID, "last_id": lastID})
		return
	}
	data := make([]ModelObject, 0, len(modelList))
	for _, model := range modelList {
		data = append(data, openAIModelObject(model))
	}
	c.JSON(http.StatusOK, ModelsResponse{Object: "list", Data: data})
}

// HandleOne 处理 GET /v1/models/{model}；模型名可能包含斜杠，因此使用通配路径
func (h *ModelsHandler) HandleOne(c *gin.Context) {
	name := strings.TrimPrefix(c.Param("model"), "/")
	modelList, ok := h.availableModels(c)
	if !ok {
		return
	}
	for _, model := range modelList {
		if model.Name != name {
			continue
		}
		if endpoint.UsesAnthropicFormat(c.Request) {
			c.JSON(http.StatusOK, anthropicModelObject(model))
		} else {
			c.JSON(http.StatusOK, openAIModelObject(model))
		}
		return
	}
	endpoint.AbortWithClientError(c, endpoint.ClientError{
		Status: http.StatusNotFound, Message: "The model '" + name + "' does not exist or is not available.", Code: "model_not_found", TraceID: middleware.GetTraceID(c),
	})
}

func (h *ModelsHandler) availableModels(c *gin.Context) ([]models.Model, bool) {
	modelList, err := h.availability.AvailableModels(c.Request.Context(), "")
	if err != nil {
		traceID := middleware.GetTraceID(c)
		h.logger.Error("查询可用模型列表异常", slog.String("trace_id", traceID), slog.String("error", err.Error()))
		endpoint.AbortWithClientError(c, endpoint.ClientError{
			Status: http.StatusInternalServerError, Message: "Failed to retrieve models", TraceID: traceID,
		})
		return nil, false
	}
	return filterModelsByTokenScope(c, modelList), true
}

func openAIModelObject(model models.Model) ModelObject {
	ownedBy := model.Vendor
	if ownedBy == "" {
		ownedBy = "hydra"
	}
	return ModelObject{ID: model.Name, Object: "model", Created: model.CreatedAt.Unix(), OwnedBy: ownedBy}
}

func anthropicModelObject(model models.Model) gin.H {
	return gin.H{"type": "model", "id": model.Name, "display_name": model.Name, "created_at": model.CreatedAt.UTC().Format(time.RFC3339)}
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
