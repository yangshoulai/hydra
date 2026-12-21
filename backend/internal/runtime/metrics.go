package runtime

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/app"
	"github.com/yangshoulai/hydra/internal/models"
	metricsService "github.com/yangshoulai/hydra/internal/service/metrics"
)

// metricsHandler 输出 Prometheus 指标；默认关闭，可选 Bearer 令牌保护。
func metricsHandler(components *app.Components, lifecycle *lifecycleState, startedAt time.Time) gin.HandlerFunc {
	return func(c *gin.Context) {
		settings := components.Services.SettingService
		ctx := c.Request.Context()
		if !settings.GetBool(ctx, models.SettingMetricsEnabled, false) {
			c.Status(http.StatusNotFound)
			return
		}
		if token := strings.TrimSpace(settings.GetString(ctx, models.SettingMetricsToken, "")); token != "" {
			provided := strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
				c.Status(http.StatusUnauthorized)
				return
			}
		}

		gauges := []metricsService.Gauge{
			{Name: "hydra_build_info", Help: "构建信息", Labels: map[string]string{"version": buildInfo.Version}, Value: 1},
			{Name: "hydra_uptime_seconds", Help: "进程运行时长", Value: time.Since(startedAt).Seconds()},
			{Name: "hydra_http_inflight_requests", Help: "在途 HTTP 请求数", Value: float64(lifecycle.inflight.Load())},
		}
		breakerCounts := map[[2]string]int{}
		for _, breaker := range components.Services.CircuitManager.SnapshotBreakers() {
			breakerCounts[[2]string{breaker.Kind, breaker.State}]++
		}
		for key, count := range breakerCounts {
			gauges = append(gauges, metricsService.Gauge{
				Name: "hydra_circuit_breakers", Help: "当前非正常状态的熔断器数量",
				Labels: map[string]string{"kind": key[0], "state": key[1]}, Value: float64(count),
			})
		}
		for queue, stat := range components.Services.ProxyService.RecorderQueues() {
			gauges = append(gauges,
				metricsService.Gauge{Name: "hydra_recorder_queue_length", Help: "异步写入队列长度", Labels: map[string]string{"queue": queue}, Value: float64(stat.Length)},
				metricsService.Gauge{Name: "hydra_recorder_queue_capacity", Help: "异步写入队列容量", Labels: map[string]string{"queue": queue}, Value: float64(stat.Capacity)},
				metricsService.Gauge{Name: "hydra_recorder_dropped_total", Help: "异步写入队列累计丢弃数", Labels: map[string]string{"queue": queue}, Value: float64(stat.Dropped)},
			)
		}
		c.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		c.Status(http.StatusOK)
		components.Services.Prometheus.Write(c.Writer, gauges)
	}
}
