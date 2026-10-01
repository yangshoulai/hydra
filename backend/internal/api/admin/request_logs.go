package admin

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/repository"
	"github.com/yangshoulai/hydra/internal/service/requestlogfile"
	"gorm.io/gorm"
)

// RequestLogHandler 请求日志处理器
type RequestLogHandler struct {
	repo   *repository.RequestLogRepository
	logger *slog.Logger
	files  requestlogfile.Store
}

// NewRequestLogHandler 创建请求日志处理器
func NewRequestLogHandler(repo *repository.RequestLogRepository, logger *slog.Logger, files requestlogfile.Store) *RequestLogHandler {
	return &RequestLogHandler{repo: repo, logger: logger, files: files}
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
	Model           string `form:"model" binding:"omitempty,max=100"`
	ChannelID       uint   `form:"channel_id" binding:"omitempty"`
	AccessTokenID   uint   `form:"access_token_id" binding:"omitempty"`
	EndpointType    string `form:"endpoint_type" binding:"omitempty,max=50"`
	Status          string `form:"status" binding:"omitempty,oneof=success failed pending"`
	HasRetry        string `form:"has_retry" binding:"omitempty,oneof=true false"`
	TraceID         string `form:"trace_id" binding:"omitempty,max=64"`
	ClientIP        string `form:"client_ip" binding:"omitempty,max=64"`

	SortBy    string `form:"sort_by" binding:"omitempty,oneof=created_at duration_ms"`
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

	filter := &repository.RequestLogFilter{
		ReasoningEffort: query.ReasoningEffort, IsStream: query.IsStream, FailureStage: query.FailureStage, MinDurationMS: query.MinDurationMS,
		Page:          query.Page,
		PageSize:      query.PageSize,
		Model:         query.Model,
		ChannelID:     query.ChannelID,
		AccessTokenID: query.AccessTokenID,
		EndpointType:  query.EndpointType,
		Status:        query.Status,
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
		g.DELETE("", h.DeleteRequestLogs)
		g.DELETE("/all", h.DeleteAllRequestLogs)
		g.GET("/:trace_id", h.GetRequestLog)
		g.GET("/:trace_id/attempts/:attempt/download", h.DownloadAttemptLog)
	}
}
