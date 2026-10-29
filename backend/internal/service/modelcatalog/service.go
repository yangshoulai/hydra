package modelcatalog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	configService "github.com/yangshoulai/hydra/internal/service/config"
	"github.com/yangshoulai/hydra/internal/service/upstreamhttp"
)

const (
	fetchTimeout     = 90 * time.Second
	maxCatalogBytes  = 64 << 20
	minCatalogModels = 50
)

// ErrSyncRunning 已有同步任务在执行
var ErrSyncRunning = errors.New("model catalog sync is already running")

// SyncResult 一次同步的结果
type SyncResult struct {
	Trigger       string    `json:"trigger"` // manual、auto
	StartedAt     time.Time `json:"started_at"`
	FinishedAt    time.Time `json:"finished_at"`
	CatalogTotal  int       `json:"catalog_total"`
	CatalogRemove int64     `json:"catalog_removed"`
	ModelsLinked  int       `json:"models_linked"`
	ModelsUpdated int       `json:"models_updated"`
}

// Status 模型库状态
type Status struct {
	SourceURL     string      `json:"source_url"`
	AutoSync      bool        `json:"auto_sync"`
	IntervalHours int         `json:"interval_hours"`
	Total         int64       `json:"total"`
	LastSyncedAt  *time.Time  `json:"last_synced_at"`
	NextSyncAt    *time.Time  `json:"next_sync_at"`
	Running       bool        `json:"running"`
	LastResult    *SyncResult `json:"last_result"`
	LastError     string      `json:"last_error"`
	LastErrorAt   *time.Time  `json:"last_error_at"`
}

// Settings 模型库同步设置
type Settings struct {
	AutoSync      bool   `json:"auto_sync"`
	IntervalHours int    `json:"interval_hours"`
	SourceURL     string `json:"source_url"`
}

// Service 模型库同步服务：拉取公开模型库、缓存到本地，并刷新开启自动同步的统一模型。
type Service struct {
	logger      *slog.Logger
	catalogRepo *repository.ModelCatalogRepository
	modelRepo   *repository.ModelRepository
	settings    *configService.SettingService
	httpClient  *upstreamhttp.HTTPClient

	baseCtx context.Context
	cancel  context.CancelFunc

	// onModelsChanged 统一模型元数据（含价格）被同步更新后回调
	onModelsChanged func()

	runMu       sync.Mutex
	statusMu    sync.RWMutex
	running     bool
	lastResult  *SyncResult
	lastError   string
	lastErrorAt *time.Time
}

// NewService 创建模型库同步服务
func NewService(
	logger *slog.Logger,
	catalogRepo *repository.ModelCatalogRepository,
	modelRepo *repository.ModelRepository,
	settings *configService.SettingService,
	httpClient *upstreamhttp.HTTPClient,
) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		logger:      logger,
		catalogRepo: catalogRepo,
		modelRepo:   modelRepo,
		settings:    settings,
		httpClient:  httpClient,
		baseCtx:     ctx,
		cancel:      cancel,
	}
}

// OnModelsChanged 注册统一模型被同步更新后的回调（如刷新价格缓存）
func (s *Service) OnModelsChanged(fn func()) { s.onModelsChanged = fn }

// Close 取消正在执行的后台同步
func (s *Service) Close() {
	s.cancel()
}

// GetSettings 读取同步设置
func (s *Service) GetSettings(ctx context.Context) Settings {
	ctx = s.settings.Snapshot(ctx)
	interval := s.settings.GetInt(ctx, models.SettingModelCatalogSyncInterval, 24)
	if interval < 1 {
		interval = 24
	}
	sourceURL := strings.TrimSpace(s.settings.GetString(ctx, models.SettingModelCatalogSourceURL, models.DefaultModelCatalogSourceURL))
	if sourceURL == "" {
		sourceURL = models.DefaultModelCatalogSourceURL
	}
	return Settings{
		AutoSync:      s.settings.GetBool(ctx, models.SettingModelCatalogAutoSync, true),
		IntervalHours: interval,
		SourceURL:     sourceURL,
	}
}

// UpdateSettings 保存同步设置
func (s *Service) UpdateSettings(ctx context.Context, settings Settings) error {
	sourceURL := strings.TrimSpace(settings.SourceURL)
	if sourceURL == "" {
		sourceURL = models.DefaultModelCatalogSourceURL
	}
	return s.settings.SetMany(ctx, map[string]string{
		models.SettingModelCatalogAutoSync:     strconv.FormatBool(settings.AutoSync),
		models.SettingModelCatalogSyncInterval: strconv.Itoa(settings.IntervalHours),
		models.SettingModelCatalogSourceURL:    sourceURL,
	})
}

// Status 查询模型库状态
func (s *Service) Status(ctx context.Context) (*Status, error) {
	settings := s.GetSettings(ctx)
	total, lastSynced, err := s.catalogRepo.Summary(ctx)
	if err != nil {
		return nil, err
	}
	status := &Status{
		SourceURL:     settings.SourceURL,
		AutoSync:      settings.AutoSync,
		IntervalHours: settings.IntervalHours,
		Total:         total,
		LastSyncedAt:  lastSynced,
	}
	if settings.AutoSync {
		next := time.Now()
		if lastSynced != nil {
			next = lastSynced.Add(time.Duration(settings.IntervalHours) * time.Hour)
		}
		status.NextSyncAt = &next
	}
	s.statusMu.RLock()
	status.Running = s.running
	status.LastResult = s.lastResult
	status.LastError = s.lastError
	status.LastErrorAt = s.lastErrorAt
	s.statusMu.RUnlock()
	return status, nil
}

// SyncIfDue 自动同步：开启自动同步且距上次同步超过间隔时执行
func (s *Service) SyncIfDue(ctx context.Context) error {
	if ctx == nil {
		ctx = s.baseCtx
	}
	settings := s.GetSettings(ctx)
	if !settings.AutoSync {
		return nil
	}
	_, lastSynced, err := s.catalogRepo.Summary(ctx)
	if err != nil {
		return err
	}
	if lastSynced != nil && time.Since(*lastSynced) < time.Duration(settings.IntervalHours)*time.Hour {
		return nil
	}
	_, err = s.Sync(ctx, "auto")
	if errors.Is(err, ErrSyncRunning) {
		return nil
	}
	return err
}

// BackgroundContext 后台任务使用的上下文，服务关闭时取消
func (s *Service) BackgroundContext() context.Context {
	return s.baseCtx
}

// Sync 拉取模型库并刷新统一模型
func (s *Service) Sync(ctx context.Context, trigger string) (*SyncResult, error) {
	if !s.runMu.TryLock() {
		return nil, ErrSyncRunning
	}
	defer s.runMu.Unlock()
	s.setRunning(true)
	defer s.setRunning(false)

	result, err := s.sync(ctx, trigger)
	s.statusMu.Lock()
	if err != nil {
		now := time.Now()
		s.lastError = err.Error()
		s.lastErrorAt = &now
	} else {
		s.lastResult = result
		s.lastError = ""
		s.lastErrorAt = nil
	}
	s.statusMu.Unlock()

	if err != nil {
		s.logger.Warn("模型库同步失败", slog.String("trigger", trigger), slog.String("error", err.Error()))
		return nil, err
	}
	s.logger.Info("模型库同步完成",
		slog.String("trigger", trigger),
		slog.Int("catalog_total", result.CatalogTotal),
		slog.Int64("catalog_removed", result.CatalogRemove),
		slog.Int("models_linked", result.ModelsLinked),
		slog.Int("models_updated", result.ModelsUpdated),
	)
	return result, nil
}

func (s *Service) setRunning(running bool) {
	s.statusMu.Lock()
	s.running = running
	s.statusMu.Unlock()
}

func (s *Service) sync(ctx context.Context, trigger string) (*SyncResult, error) {
	result := &SyncResult{Trigger: trigger, StartedAt: time.Now()}
	settings := s.GetSettings(ctx)

	data, err := s.fetch(ctx, settings.SourceURL)
	if err != nil {
		return nil, err
	}
	syncedAt := time.Now()
	entries, err := ParseModelsDev(data, syncedAt)
	if err != nil {
		return nil, err
	}
	// 数据源异常返回极少条目时拒绝覆盖，避免误删本地模型库
	if len(entries) < minCatalogModels {
		return nil, fmt.Errorf("模型库数据异常：仅解析到 %d 个模型", len(entries))
	}
	removed, err := s.catalogRepo.ReplaceAll(ctx, entries, syncedAt)
	if err != nil {
		return nil, fmt.Errorf("保存模型库失败: %w", err)
	}
	result.CatalogTotal = len(entries)
	result.CatalogRemove = removed

	linked, updated, err := s.RefreshModels(ctx, entries)
	if err != nil {
		return nil, fmt.Errorf("刷新统一模型失败: %w", err)
	}
	result.ModelsLinked = linked
	result.ModelsUpdated = updated
	if linked+updated > 0 && s.onModelsChanged != nil {
		s.onModelsChanged()
	}
	result.FinishedAt = time.Now()
	return result, nil
}

func (s *Service) fetch(ctx context.Context, sourceURL string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, fmt.Errorf("创建模型库请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	upstreamhttp.ApplyUserAgent(req, "Hydra-Gateway")

	resp, err := s.httpClient.DoWithProxy(req, "", true)
	if err != nil {
		return nil, fmt.Errorf("获取模型库失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("模型库返回状态码 %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取模型库失败: %w", err)
	}
	if len(data) > maxCatalogBytes {
		return nil, fmt.Errorf("模型库数据超过 %d MiB 上限", maxCatalogBytes>>20)
	}
	return data, nil
}

// RefreshModels 用模型库数据刷新开启自动同步的统一模型，返回新关联数与更新数。
func (s *Service) RefreshModels(ctx context.Context, entries []models.ModelCatalogEntry) (linked, updated int, err error) {
	if entries == nil {
		entries, err = s.catalogRepo.All(ctx)
		if err != nil {
			return 0, 0, err
		}
	}
	list, err := s.modelRepo.ListAutoSync(ctx)
	if err != nil {
		return 0, 0, err
	}
	index := NewIndex(entries)
	now := time.Now()
	for i := range list {
		model := &list[i]
		entry := index.Match(model.Name, model.Vendor, model.CatalogID)
		if entry == nil {
			continue
		}
		wasLinked := model.CatalogID != nil && *model.CatalogID == entry.ID
		if !ApplyEntry(model, entry) && wasLinked {
			continue
		}
		model.SyncedAt = &now
		if err := s.modelRepo.Update(ctx, model); err != nil {
			return linked, updated, err
		}
		if wasLinked {
			updated++
		} else {
			linked++
		}
	}
	return linked, updated, nil
}

// ApplyEntry 将模型库条目写入统一模型，返回元数据是否发生变化
func ApplyEntry(model *models.Model, entry *models.ModelCatalogEntry) bool {
	changed := !reflect.DeepEqual(model.ModelSpec, entry.ModelSpec) ||
		model.Vendor != entry.Vendor ||
		model.CatalogID == nil || *model.CatalogID != entry.ID
	model.ModelSpec = entry.ModelSpec
	model.Vendor = entry.Vendor
	id := entry.ID
	model.CatalogID = &id
	return changed
}

// Index 模型库查找索引
type Index struct {
	byID      map[string]*models.ModelCatalogEntry
	byModelID map[string][]*models.ModelCatalogEntry
}

// NewIndex 构建模型库索引
func NewIndex(entries []models.ModelCatalogEntry) *Index {
	index := &Index{
		byID:      make(map[string]*models.ModelCatalogEntry, len(entries)),
		byModelID: make(map[string][]*models.ModelCatalogEntry, len(entries)),
	}
	for i := range entries {
		entry := &entries[i]
		index.byID[strings.ToLower(entry.ID)] = entry
		key := strings.ToLower(entry.ModelID)
		index.byModelID[key] = append(index.byModelID[key], entry)
	}
	return index
}

// Match 为统一模型查找模型库条目：
// 已关联则按关联 ID；否则按名称精确匹配（支持 "vendor/model" 写法），
// 名称在多个厂商下重复时用模型的厂商消歧，无法唯一确定则不关联。
func (idx *Index) Match(name, vendor string, catalogID *string) *models.ModelCatalogEntry {
	if catalogID != nil && *catalogID != "" {
		return idx.byID[strings.ToLower(*catalogID)]
	}
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return nil
	}
	if entry, ok := idx.byID[key]; ok {
		return entry
	}
	candidates := idx.byModelID[key]
	if len(candidates) == 0 {
		if _, modelID, ok := strings.Cut(key, "/"); ok {
			candidates = idx.byModelID[modelID]
		}
	}
	vendor = strings.ToLower(strings.TrimSpace(vendor))
	if vendor != "" {
		filtered := candidates[:0:0]
		for _, entry := range candidates {
			if entry.Vendor == vendor {
				filtered = append(filtered, entry)
			}
		}
		candidates = filtered
	}
	if len(candidates) != 1 {
		return nil
	}
	return candidates[0]
}
