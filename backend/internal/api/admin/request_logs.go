package admin

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/middleware"
	"github.com/yangshoulai/hydra/internal/repository"
	modeltestService "github.com/yangshoulai/hydra/internal/service/modeltest"
	"github.com/yangshoulai/hydra/internal/service/requestlogfile"
	"gorm.io/gorm"
)

// RequestLogHandler 请求日志处理器
type RequestLogHandler struct {
	repo     *repository.RequestLogRepository
	logger   *slog.Logger
	files    requestlogfile.Store
	replayer *modeltestService.Service
}

// NewRequestLogHandler 创建请求日志处理器
func NewRequestLogHandler(repo *repository.RequestLogRepository, logger *slog.Logger, files requestlogfile.Store, replayer *modeltestService.Service) *RequestLogHandler {
	return &RequestLogHandler{repo: repo, logger: logger, files: files, replayer: replayer}
}

// RequestLogListQuery 请求日志列表查询参数
type RequestLogListQuery struct {
	Page     int `form:"page" binding:"omitempty,min=1"`
	PageSize int `form:"page_size" binding:"omitempty,min=1,max=500"`

	StartAtMS int64 `form:"start_at_ms" binding:"omitempty,min=0"` // Unix milli
	EndAtMS   int64 `form:"end_at_ms" binding:"omitempty,min=0"`

	ReasoningEffort string `form:"reasoning_effort" binding:"omitempty,max=50"`
	IsStream        *bool  `form:"is_stream"`
	FailureStage    string `form:"failure_stage" binding:"omitempty,max=50"`
	MinDurationMS   int64  `form:"min_duration_ms" binding:"omitempty,min=0"`
	MinFirstMS      int64  `form:"min_first_content_ms" binding:"omitempty,min=0"`
	FailureType     string `form:"failure_type" binding:"omitempty,max=30"`
	FailureScope    string `form:"failure_scope" binding:"omitempty,max=30"`
	StatusCode      int    `form:"status_code" binding:"omitempty,min=0,max=999"`
	Model           string `form:"model" binding:"omitempty,max=100"`
	ChannelID       uint   `form:"channel_id" binding:"omitempty"`
	AccessTokenID   uint   `form:"access_token_id" binding:"omitempty"`
	EndpointType    string `form:"endpoint_type" binding:"omitempty,max=50"`
	Status          string `form:"status" binding:"omitempty,oneof=success failed pending cancelled interrupted"`
	Converted       *bool  `form:"converted"`
	HasRetry        string `form:"has_retry" binding:"omitempty,oneof=true false"`
	TraceID         string `form:"trace_id" binding:"omitempty,max=64"`
	ClientIP        string `form:"client_ip" binding:"omitempty,max=64"`

	SortBy    string `form:"sort_by" binding:"omitempty,oneof=created_at duration_ms first_content_ms"`
	SortOrder string `form:"sort_order" binding:"omitempty,oneof=asc desc"`
}

type DeleteRequestLogsRequest struct {
	IDs []uint `json:"ids" binding:"required,min=1,dive,gt=0"`
}

// ListRequestLogs 获取请求日志列表（分页 + 筛选）
func (h *RequestLogHandler) ListRequestLogs(c *gin.Context) {
	var query RequestLogListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	filter := query.toFilter()

	items, total, err := h.repo.List(c.Request.Context(), filter)
	if err != nil {
		h.logger.Warn("查询请求日志失败", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询请求日志失败"})
		return
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}

	c.JSON(http.StatusOK, gin.H{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

// GetRequestLog 按 trace_id 获取请求日志完整数据（主 + detail + attempts）
func (h *RequestLogHandler) GetRequestLog(c *gin.Context) {
	traceID := c.Param("trace_id")
	if traceID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "trace_id 不能为空"})
		return
	}

	full, err := h.repo.GetFull(c.Request.Context(), traceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "请求日志不存在"})
			return
		}
		h.logger.Warn("查询请求日志详情失败",
			slog.String("trace_id", traceID),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询请求日志详情失败"})
		return
	}
	for _, attempt := range full.Attempts {
		path, pathErr := h.files.Path(traceID, attempt.AttemptNum)
		if pathErr == nil {
			if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
				attempt.HasLogFile = true
			}
		}
	}
	if len(full.Attempts) == 0 {
		if path, pathErr := h.files.Path(traceID, 0); pathErr == nil {
			if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
				full.HasClientLogFile = true
			}
		}
	}
	full.HasRequestBody = h.files.HasRequestBody(traceID)

	c.JSON(http.StatusOK, full)
}

// DownloadAttemptLog 下载单次调用的调试文件，路由位于管理员鉴权组内。
func (h *RequestLogHandler) DownloadAttemptLog(c *gin.Context) {
	traceID := c.Param("trace_id")
	attempt, err := strconv.Atoi(c.Param("attempt"))
	if err != nil || attempt < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尝试序号无效"})
		return
	}
	full, err := h.repo.GetFull(c.Request.Context(), traceID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "请求日志不存在"})
		return
	}
	valid := attempt == 0 && len(full.Attempts) == 0
	for _, row := range full.Attempts {
		if row.AttemptNum == attempt {
			valid = true
			break
		}
	}
	if !valid {
		c.JSON(http.StatusNotFound, gin.H{"error": "调用记录不存在"})
		return
	}
	path, err := h.files.Path(traceID, attempt)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求日志标识无效"})
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		c.JSON(http.StatusNotFound, gin.H{"error": "调用日志文件不存在或已过期"})
		return
	}
	c.FileAttachment(path, fmt.Sprintf("%s_%d.log", traceID, attempt))
}

// DeleteRequestLogs 批量删除请求日志，同时删除关联 detail / attempts。
func (h *RequestLogHandler) DeleteRequestLogs(c *gin.Context) {
	var req DeleteRequestLogsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	traceIDs, err := h.repo.TraceIDsByIDs(c.Request.Context(), req.IDs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询请求日志失败"})
		return
	}
	deleted, err := h.repo.DeleteByIDs(c.Request.Context(), req.IDs)
	if err != nil {
		h.logger.Warn("删除请求日志失败",
			slog.Any("ids", req.IDs),
			slog.String("error", err.Error()),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除请求日志失败"})
		return
	}
	for _, traceID := range traceIDs {
		if err := h.files.RemoveTrace(traceID); err != nil {
			h.logger.Warn("删除请求日志文件失败", slog.String("trace_id", traceID), slog.String("error", err.Error()))
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"deleted_count": deleted,
	})
}

// DeleteAllRequestLogs 删除所有已完成或已中断的请求日志及其报文文件。
func (h *RequestLogHandler) DeleteAllRequestLogs(c *gin.Context) {
	traceIDs, deleted, err := h.repo.DeleteAll(c.Request.Context())
	if err != nil {
		h.logger.Warn("删除全部请求日志失败", slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除全部请求日志失败"})
		return
	}
	for _, traceID := range traceIDs {
		if err := h.files.RemoveTrace(traceID); err != nil {
			h.logger.Warn("删除请求日志文件失败", slog.String("trace_id", traceID), slog.String("error", err.Error()))
		}
	}
	c.JSON(http.StatusOK, gin.H{"deleted_count": deleted})
}

// RegisterRoutes 注册请求日志路由
func (h *RequestLogHandler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group("/request-logs")
	{
		g.GET("", h.ListRequestLogs)
		g.GET("/export", h.ExportRequestLogs)
		g.DELETE("", h.DeleteRequestLogs)
		g.DELETE("/all", h.DeleteAllRequestLogs)
		g.GET("/:trace_id", h.GetRequestLog)
		g.GET("/:trace_id/attempts/:attempt/download", h.DownloadAttemptLog)
		g.POST("/:trace_id/replay", h.ReplayRequestLog)
	}
}

// toFilter 把查询参数转换为仓储过滤条件（列表与导出共用）
func (query RequestLogListQuery) toFilter() *repository.RequestLogFilter {
	filter := &repository.RequestLogFilter{
		ReasoningEffort: query.ReasoningEffort, IsStream: query.IsStream, FailureStage: query.FailureStage, MinDurationMS: query.MinDurationMS,
		MinFirstMS: query.MinFirstMS, FailureType: query.FailureType, FailureScope: query.FailureScope, StatusCode: query.StatusCode,
		Page:          query.Page,
		PageSize:      query.PageSize,
		Model:         query.Model,
		ChannelID:     query.ChannelID,
		AccessTokenID: query.AccessTokenID,
		EndpointType:  query.EndpointType,
		Status:        query.Status,
		Converted:     query.Converted,
		TraceID:       query.TraceID,
		ClientIP:      query.ClientIP,
		SortBy:        query.SortBy,
		SortOrder:     query.SortOrder,
	}
	if query.StartAtMS > 0 {
		t := time.UnixMilli(query.StartAtMS)
		filter.StartedAt = &t
	}
	if query.EndAtMS > 0 {
		t := time.UnixMilli(query.EndAtMS)
		filter.EndAt = &t
	}
	switch query.HasRetry {
	case "true":
		b := true
		filter.HasRetry = &b
	case "false":
		b := false
		filter.HasRetry = &b
	}
	return filter
}

const maxExportRows = 50000

// ExportRequestLogs 按当前筛选条件导出 CSV（最多 5 万行）
// GET /admin/api/request-logs/export
func (h *RequestLogHandler) ExportRequestLogs(c *gin.Context) {
	var query RequestLogListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	filter := query.toFilter()
	filter.PageSize = 500
	filename := fmt.Sprintf("hydra-request-logs-%s.csv", time.Now().Format("20060102-150405"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Status(http.StatusOK)
	// UTF-8 BOM：Excel 直接打开时正确识别中文
	_, _ = c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"time", "trace_id", "status", "status_code", "model", "endpoint_type", "upstream_endpoint_type", "stream", "channel", "channel_model",
		"token", "client_ip", "duration_ms", "first_content_ms", "attempts", "retries", "prompt_tokens", "completion_tokens", "cost_usd",
		"failure_type", "failure_scope", "failure_stage", "error"})
	written := 0
	for page := 1; written < maxExportRows; page++ {
		filter.Page = page
		items, _, err := h.repo.List(c.Request.Context(), filter)
		if err != nil {
			h.logger.Warn("导出请求日志失败", slog.String("error", err.Error()))
			break
		}
		for _, item := range items {
			status := item.ProcessingStatus
			if status == "completed" {
				status = map[bool]string{true: "success", false: "failed"}[item.Success]
			}
			_ = w.Write([]string{
				item.CreatedAt.Local().Format("2006-01-02 15:04:05"), item.TraceID, status, itoaOrEmpty(int64(item.StatusCode)),
				item.Model, item.EndpointType, item.UpstreamEndpointType, strconv.FormatBool(item.IsStream), item.FinalChannelName, item.FinalChannelModel,
				item.AccessTokenName, item.ClientIP, strconv.FormatInt(item.DurationMS, 10), ptrIntOrEmpty(item.FirstContentMS),
				strconv.Itoa(item.RouteAttempts), strconv.Itoa(item.RetryCount), itoaOrEmpty(item.PromptTokens), itoaOrEmpty(item.CompletionTokens),
				ptrFloatOrEmpty(item.CostUSD), csvBlank(item.FailureType), csvBlank(item.FailureScope), csvBlank(item.FailureStage), csvBlank(item.ErrorMessage),
			})
			written++
		}
		w.Flush()
		if len(items) < filter.PageSize {
			break
		}
	}
	w.Flush()
}

func itoaOrEmpty(n int64) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func ptrIntOrEmpty(n *int64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(*n, 10)
}

func ptrFloatOrEmpty(f *float64) string {
	if f == nil {
		return ""
	}
	return strconv.FormatFloat(*f, 'f', -1, 64)
}

// csvBlank 展示层把历史 "-" / "none" 占位视为空
func csvBlank(value string) string {
	if value == "-" || value == "none" {
		return ""
	}
	return value
}

type replayRequestBody struct {
	ModelConfigID uint `json:"model_config_id" binding:"required"`
}

// ReplayRequestLog 使用调试模式保存的原始请求体重放到指定渠道模型配置
// POST /admin/api/request-logs/:trace_id/replay
func (h *RequestLogHandler) ReplayRequestLog(c *gin.Context) {
	if h.replayer == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "重放服务未初始化"})
		return
	}
	traceID := c.Param("trace_id")
	var req replayRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要重放的渠道模型"})
		return
	}
	full, err := h.repo.GetFull(c.Request.Context(), traceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "请求日志不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询请求日志失败"})
		return
	}
	body, err := h.files.ReadRequestBody(traceID)
	if err != nil || len(body) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "该请求没有保存原始请求体（需在调试模式下产生的请求才能重放）"})
		return
	}
	contentType := ""
	if full.Detail != nil {
		contentType = headerFromJSON(full.Detail.RequestHeadersJSON, "Content-Type")
	}
	result, err := h.replayer.Replay(c.Request.Context(), middleware.GetTraceID(c), modeltestService.ReplayRequest{
		ModelConfigID: req.ModelConfigID, EndpointType: full.Log.EndpointType, Body: body, ContentType: contentType,
	})
	if err != nil {
		var inputErr *modeltestService.InputError
		if errors.As(err, &inputErr) || errors.Is(err, modeltestService.ErrChannelNotFound) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		h.logger.Warn("重放请求失败", slog.String("trace_id", traceID), slog.String("error", err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "重放失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
}

func headerFromJSON(raw, name string) string {
	var headers map[string][]string
	if json.Unmarshal([]byte(raw), &headers) != nil {
		return ""
	}
	for key, values := range headers {
		if strings.EqualFold(key, name) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}
