package admin

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/repository"
)

// CircuitEventHandler 熔断事件时间线
type CircuitEventHandler struct {
	repo *repository.CircuitEventRepository
}

// NewCircuitEventHandler 创建熔断事件处理器
func NewCircuitEventHandler(repo *repository.CircuitEventRepository) *CircuitEventHandler {
	return &CircuitEventHandler{repo: repo}
}

// RegisterRoutes 注册路由
func (h *CircuitEventHandler) RegisterRoutes(r *gin.RouterGroup) {
	r.GET("/circuit-events", h.List)
}

type circuitEventQuery struct {
	Page      int    `form:"page"`
	PageSize  int    `form:"page_size"`
	Kind      string `form:"kind" binding:"omitempty,oneof=key model"`
	TargetID  uint   `form:"target_id"`
	ChannelID uint   `form:"channel_id"`
	Event     string `form:"event" binding:"omitempty,oneof=cooling inactive recovered rate_limited manual_clear"`
	StartedAt string `form:"started_at"`
	EndAt     string `form:"end_at"`
}

// List GET /admin/api/circuit-events
func (h *CircuitEventHandler) List(c *gin.Context) {
	var q circuitEventQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误", "message": err.Error()})
		return
	}
	filter := repository.CircuitEventFilter{
		Page: q.Page, PageSize: q.PageSize, Kind: q.Kind, TargetID: q.TargetID,
		ChannelID: q.ChannelID, Event: q.Event,
	}
	if t, ok := parseOptionalTime(q.StartedAt); ok {
		filter.StartedAt = &t
	}
	if t, ok := parseOptionalTime(q.EndAt); ok {
		filter.EndAt = &t
	}
	events, total, err := h.repo.List(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询熔断事件失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": events, "total": total})
}

func parseOptionalTime(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
