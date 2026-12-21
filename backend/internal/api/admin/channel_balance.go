package admin

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/repository"
	balanceService "github.com/yangshoulai/hydra/internal/service/balance"
)

// ChannelBalanceHandler 渠道余额查询
type ChannelBalanceHandler struct {
	channels *repository.ChannelRepository
	balance  *balanceService.Service
}

// NewChannelBalanceHandler 创建渠道余额处理器
func NewChannelBalanceHandler(channels *repository.ChannelRepository, balance *balanceService.Service) *ChannelBalanceHandler {
	return &ChannelBalanceHandler{channels: channels, balance: balance}
}

// RegisterRoutes 注册路由
func (h *ChannelBalanceHandler) RegisterRoutes(r *gin.RouterGroup) {
	r.POST("/channels/:id/balance/refresh", h.Refresh)
}

// Refresh 立即查询渠道全部启用密钥的余额
// POST /admin/api/channels/:id/balance/refresh
func (h *ChannelBalanceHandler) Refresh(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid channel id"})
		return
	}
	channel, err := h.channels.FindByID(c.Request.Context(), uint(id))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to find channel"})
		return
	}
	if channel == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "channel not found"})
		return
	}
	if channel.BalanceProvider == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "该渠道未配置余额查询方式"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": h.balance.RefreshChannel(c.Request.Context(), channel)})
}
