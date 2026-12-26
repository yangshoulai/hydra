package admin

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/app"
	"github.com/yangshoulai/hydra/internal/models"
	configService "github.com/yangshoulai/hydra/internal/service/config"
	loggerutil "github.com/yangshoulai/hydra/internal/service/logger"
)

type SystemToolsHandler struct {
	components *app.Components
	dataDir    string
	backupMu   sync.Mutex
}

func NewSystemToolsHandler(components *app.Components) *SystemToolsHandler {
	return &SystemToolsHandler{components: components, dataDir: filepath.Dir(filepath.Dir(components.Services.ProxyService.AttemptLogStore().Dir))}
}
func (h *SystemToolsHandler) RegisterRoutes(router *gin.RouterGroup) {
	router.GET("/system/status", h.Status)
	router.GET("/system/performance", h.Performance)
	router.GET("/system/route-diagnosis", h.RouteDiagnosis)
	router.GET("/system/config-export", h.ExportConfig)
	router.GET("/system/backups", h.ListBackups)
	router.POST("/system/backups", h.CreateBackup)
	router.GET("/system/backups/:name", h.DownloadBackup)
}
func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
			if info, e := entry.Info(); e == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}
func (h *SystemToolsHandler) Status(c *gin.Context) {
	var oldest struct{ CreatedAt *time.Time }
	if err := h.components.DB.WithContext(c.Request.Context()).Model(&models.RequestLog{}).Select("created_at").Order("created_at ASC").Limit(1).Scan(&oldest).Error; err != nil {
		c.JSON(500, gin.H{"error": "获取存储状态失败"})
		return
	}
	var versions []struct {
		Version   string
		AppliedAt time.Time
	}
	_ = h.components.DB.WithContext(c.Request.Context()).Table("schema_migrations").Order("applied_at DESC").Scan(&versions).Error
	size := int64(0)
	if info, err := os.Stat(filepath.Join(h.dataDir, "hydra.db")); err == nil {
		size = info.Size()
	}
	c.JSON(200, gin.H{"data": gin.H{
		"database_bytes": size, "wal_bytes": fileSize(filepath.Join(h.dataDir, "hydra.db-wal")), "request_log_bytes": dirSize(filepath.Join(h.dataDir, "logs", "requests")), "system_log_bytes": dirSize(filepath.Join(h.dataDir, "logs")), "backup_bytes": dirSize(filepath.Join(h.dataDir, "backups")),
		"oldest_request_at": oldest.CreatedAt, "migrations": versions, "jobs": h.components.Services.CronScheduler.JobStatus(),
		"log_retention_days": h.components.Services.SettingService.GetInt(c.Request.Context(), models.SettingLogRetentionDays, 30),
		"usage_retention":    "independent", "recorder_errors": h.components.Services.ProxyService.RecorderErrors(), "recorder_queues": h.components.Services.ProxyService.RecorderQueues(),
	}})
}
func fileSize(path string) int64 {
	if info, err := os.Stat(path); err == nil {
		return info.Size()
	}
	return 0
}
func (h *SystemToolsHandler) ExportConfig(c *gin.Context) {
	rows, err := h.components.Repos.SystemSettingRepo.GetAll(c.Request.Context())
	if err != nil {
		c.JSON(500, gin.H{"error": "导出失败"})
		return
	}
	values := make(map[string]string)
	omitted := []string{}
	known := make(map[string]bool)
	for _, setting := range configService.DefaultSettings {
		known[setting.Key] = true
	}
	for _, row := range rows {
		// 未知扩展配置可能包含凭据，默认不纳入导出。
		if !known[row.Key] {
			omitted = append(omitted, row.Key)
			continue
		}
		switch row.Key {
		case models.SettingSecurityJWTSecret, models.SettingNotificationTelegramBotToken, models.SettingModelTestClientHeaderProfiles:
			omitted = append(omitted, row.Key)
		case models.SettingProxyNetworkURL:
			values[row.Key] = loggerutil.SafeURLForLog(row.Value)
		default:
			values[row.Key] = row.Value
		}
	}
	c.Header("Content-Disposition", `attachment; filename="hydra-settings.json"`)
	c.JSON(200, gin.H{"schema_version": 1, "settings": values, "omitted_sensitive_fields": omitted, "exported_at": time.Now()})
}
func (h *SystemToolsHandler) ListBackups(c *gin.Context) {
	entries, err := os.ReadDir(filepath.Join(h.dataDir, "backups"))
	if err != nil && !os.IsNotExist(err) {
		c.JSON(500, gin.H{"error": "获取备份列表失败"})
		return
	}
	rows := make([]gin.H, 0)
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(entry.Name(), ".db") {
			continue
		}
		info, e := entry.Info()
		if e == nil {
			rows = append(rows, gin.H{"name": entry.Name(), "size": info.Size(), "created_at": info.ModTime()})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i]["name"].(string) > rows[j]["name"].(string) })
	c.JSON(200, gin.H{"data": rows})
}
func (h *SystemToolsHandler) CreateBackup(c *gin.Context) {
	if !h.backupMu.TryLock() {
		c.JSON(http.StatusConflict, gin.H{"error": "已有备份正在创建"})
		return
	}
	defer h.backupMu.Unlock()
	dir := filepath.Join(h.dataDir, "backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		c.JSON(500, gin.H{"error": "创建备份目录失败"})
		return
	}
	name := "hydra-manual-" + time.Now().UTC().Format("20060102T150405.000000000") + ".db"
	path := filepath.Join(dir, name)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	if err := h.components.DB.WithContext(ctx).Exec("VACUUM INTO '" + strings.ReplaceAll(path, "'", "''") + "'").Error; err != nil {
		c.JSON(500, gin.H{"error": "创建一致性备份失败"})
		return
	}
	if err := os.Chmod(path, 0600); err != nil {
		c.JSON(500, gin.H{"error": "设置备份权限失败"})
		return
	}
	c.JSON(201, gin.H{"data": gin.H{"name": name, "size": fileSize(path)}})
}
func (h *SystemToolsHandler) DownloadBackup(c *gin.Context) {
	name := c.Param("name")
	if filepath.Base(name) != name || !strings.HasPrefix(name, "hydra-") || !strings.HasSuffix(name, ".db") {
		c.JSON(400, gin.H{"error": "备份名称无效"})
		return
	}
	path := filepath.Join(h.dataDir, "backups", name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		c.JSON(404, gin.H{"error": "备份不存在"})
		return
	}
	c.FileAttachment(path, name)
}

// breakerStateText 熔断状态的中文说明
func breakerStateText(state string) string {
	switch state {
	case "cooling":
		return "熔断冷却中"
	case "half_open":
		return "熔断恢复探测中"
	case "rate_limited":
		return "上游限流冷却中"
	case "inactive":
		return "因故障已停用"
	}
	return "熔断状态：" + state
}

type routeDiagnosisQuery struct {
	Model         string `form:"model" binding:"required,max=100"`
	Endpoint      string `form:"endpoint" binding:"required"`
	AccessTokenID uint   `form:"access_token_id"`
}
type diagnosticKey struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
}
type diagnosticRoute struct {
	ChannelID     uint   `json:"channel_id"`
	ChannelName   string `json:"channel_name"`
	ModelConfigID uint   `json:"model_config_id"`
	ChannelModel  string `json:"channel_model"`
	Weight        int    `json:"weight"`
	Priority      int    `json:"priority"`
	// UpstreamEndpointType 配置了协议转换时上游实际使用的端点类型
	UpstreamEndpointType string `json:"upstream_endpoint_type,omitempty"`
	Available            bool   `json:"available"`
	// ActiveTier 是否处于当前生效的优先级层（可用路由中优先级最高的一层）
	ActiveTier bool            `json:"active_tier"`
	Reasons    []string        `json:"reasons"`
	Keys       []diagnosticKey `json:"keys"`
}

func (h *SystemToolsHandler) RouteDiagnosis(c *gin.Context) {
	var q routeDiagnosisQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		c.JSON(400, gin.H{"error": "请提供模型和端点类型"})
		return
	}
	channels, err := h.components.Repos.ChannelRepo.FindAll(c.Request.Context())
	if err != nil {
		c.JSON(500, gin.H{"error": "获取渠道失败"})
		return
	}
	tokenAllowed := true
	tokenChecked := false
	if q.AccessTokenID != 0 {
		token, err := h.components.Repos.AccessTokenRepo.FindByID(c.Request.Context(), q.AccessTokenID)
		if err != nil || token == nil {
			c.JSON(404, gin.H{"error": "访问令牌不存在"})
			return
		}
		tokenAllowed = token.IsActive() && token.AllowedModels.Contains(q.Model)
		tokenChecked = true
	}
	blockedKeys := map[uint]string{}
	blockedModels := map[uint]string{}
	for _, breaker := range h.components.Services.CircuitManager.SnapshotBreakers() {
		if breaker.Kind == "key" {
			blockedKeys[breaker.ID] = breaker.State
		} else {
			blockedModels[breaker.ID] = breaker.State
		}
	}
	routes := []diagnosticRoute{}
	for _, channel := range channels {
		for _, config := range channel.ModelConfigs {
			if config.Model != q.Model {
				continue
			}
			route := diagnosticRoute{ChannelID: channel.ID, ChannelName: channel.Name, ModelConfigID: config.ID, ChannelModel: config.ChannelModel, Weight: config.Weight, Priority: config.Priority, UpstreamEndpointType: config.ProtocolMap[q.Endpoint], Reasons: []string{}, Keys: []diagnosticKey{}}
			if channel.Status != "active" {
				route.Reasons = append(route.Reasons, "渠道已停用")
			}
			if config.Status != "active" {
				route.Reasons = append(route.Reasons, "模型配置已停用")
			}
			supported := false
			for _, typ := range config.EndpointTypes {
				if typ == q.Endpoint {
					supported = true
				}
			}
			if !supported {
				route.Reasons = append(route.Reasons, "端点类型不匹配")
			}
			if state := blockedModels[config.ID]; state != "" {
				route.Reasons = append(route.Reasons, "模型"+breakerStateText(state))
			}
			if !tokenAllowed {
				route.Reasons = append(route.Reasons, "访问令牌已停用、过期或无模型权限")
			}
			availableKeys := 0
			for _, key := range channel.ChannelKeys {
				item := diagnosticKey{ID: key.ID, Name: key.Remark, Available: true}
				if key.Status != "active" {
					item.Available = false
					item.Reason = "密钥已停用"
				} else if state := blockedKeys[key.ID]; state != "" {
					item.Available = false
					item.Reason = breakerStateText(state)
				}
				if item.Available {
					availableKeys++
				}
				route.Keys = append(route.Keys, item)
			}
			if availableKeys == 0 {
				route.Reasons = append(route.Reasons, "没有可用密钥")
			}
			route.Available = len(route.Reasons) == 0
			routes = append(routes, route)
		}
	}
	topPriority, hasAvailable := 0, false
	for _, route := range routes {
		if route.Available && (!hasAvailable || route.Priority > topPriority) {
			topPriority, hasAvailable = route.Priority, true
		}
	}
	for i := range routes {
		routes[i].ActiveTier = routes[i].Available && routes[i].Priority == topPriority
	}
	c.JSON(200, gin.H{"data": routes, "token_permission_checked": tokenChecked, "note": fmt.Sprintf("只读诊断，共 %d 个模型配置；未发起模型请求或领取熔断探测名额", len(routes))})
}

func (h *SystemToolsHandler) Performance(c *gin.Context) {
	group := c.DefaultQuery("group", "model")
	field := "model"
	switch group {
	case "model":
	case "channel":
		field = "final_channel_name"
	case "channel_model":
		field = "(final_channel_name || ' / ' || final_channel_model)"
	default:
		c.JSON(400, gin.H{"error": "统计分组无效"})
		return
	}
	type row struct {
		Name              string `json:"name"`
		Requests          int    `json:"requests"`
		P50               int64  `json:"p50_ms"`
		P95               int64  `json:"p95_ms"`
		FirstP50          *int64 `json:"first_p50_ms"`
		FirstP95          *int64 `json:"first_p95_ms"`
		RetryRequests     int    `json:"retry_requests"`
		RecoveredRequests int    `json:"recovered_requests"`
		SuccessRequests   int    `json:"success_requests"`
		// OutputTPS 成功请求的输出吞吐（输出 token / 首字之后的生成耗时）
		OutputTPS *float64 `json:"output_tokens_per_sec"`
	}
	var rows []row
	// 分组字段只来自固定白名单。首内容耗时不包含 Hydra 自行注入的保活空白。
	query := fmt.Sprintf(`WITH durations AS (
 SELECT %s AS name,duration_ms,first_content_ms,completion_tokens,retry_count,success,ROW_NUMBER() OVER(PARTITION BY %s ORDER BY duration_ms) AS rn,COUNT(*) OVER(PARTITION BY %s) AS n
 FROM request_logs WHERE created_at >= ? AND processing_status = 'completed' AND %s <> ''
 ), firsts AS (
 SELECT %s AS name,first_content_ms,ROW_NUMBER() OVER(PARTITION BY %s ORDER BY first_content_ms) AS rn,COUNT(*) OVER(PARTITION BY %s) AS n
 FROM request_logs WHERE created_at >= ? AND processing_status = 'completed' AND first_content_ms IS NOT NULL AND %s <> ''
 ), first_stats AS (
 SELECT name,MAX(CASE WHEN rn=(n*50+99)/100 THEN first_content_ms END) AS first_p50_ms,MAX(CASE WHEN rn=(n*95+99)/100 THEN first_content_ms END) AS first_p95_ms FROM firsts GROUP BY name
 ) SELECT d.name,COUNT(*) AS requests,MAX(CASE WHEN rn=(n*50+99)/100 THEN duration_ms END) AS p50,MAX(CASE WHEN rn=(n*95+99)/100 THEN duration_ms END) AS p95,
 SUM(CASE WHEN retry_count>0 THEN 1 ELSE 0 END) AS retry_requests,SUM(CASE WHEN retry_count>0 AND success=1 THEN 1 ELSE 0 END) AS recovered_requests,
 SUM(CASE WHEN success=1 THEN 1 ELSE 0 END) AS success_requests,
 SUM(CASE WHEN success=1 AND completion_tokens>0 AND first_content_ms IS NOT NULL AND duration_ms>first_content_ms THEN completion_tokens END)*1000.0/
 NULLIF(SUM(CASE WHEN success=1 AND completion_tokens>0 AND first_content_ms IS NOT NULL AND duration_ms>first_content_ms THEN duration_ms-first_content_ms END),0) AS output_tps,
 MAX(f.first_p50_ms) AS first_p50,MAX(f.first_p95_ms) AS first_p95 FROM durations d LEFT JOIN first_stats f ON f.name=d.name GROUP BY d.name ORDER BY requests DESC`, field, field, field, field, field, field, field, field)
	since := time.Now().Add(-24 * time.Hour)
	if err := h.components.DB.WithContext(c.Request.Context()).Raw(query, since, since).Scan(&rows).Error; err != nil {
		c.JSON(500, gin.H{"error": "获取延迟统计失败"})
		return
	}
	if rows == nil {
		rows = []row{}
	}
	c.JSON(200, gin.H{"data": rows})
}
