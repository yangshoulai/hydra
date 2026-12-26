package admin

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"github.com/yangshoulai/hydra/internal/service/availability"
	"github.com/yangshoulai/hydra/internal/service/modelcatalog"
	"github.com/yangshoulai/hydra/internal/service/pricing"
)

// 错误定义
var (
	ErrInvalidInput        = errors.New("invalid input")
	ErrModelNameExists     = errors.New("model name already exists")
	ErrModelNotFound       = errors.New("model not found")
	ErrModelInUse          = errors.New("model is in use by channel configurations")
	ErrCatalogEntryMissing = errors.New("model catalog entry not found")
)

// ModelService 统一模型服务
type ModelService struct {
	modelRepo       *repository.ModelRepository
	modelConfigRepo *repository.ChannelModelConfigRepository
	catalogRepo     *repository.ModelCatalogRepository
	accessTokenRepo *repository.AccessTokenRepository
	logger          *slog.Logger

	availability *availability.Service
	priceBook    *pricing.Book
}

// SetAvailability 设置模型可用性服务，用于在列表中标记模型当前是否可被调用
func (s *ModelService) SetAvailability(svc *availability.Service) { s.availability = svc }

// SetPriceBook 设置价格表，模型变更后使其缓存失效
func (s *ModelService) SetPriceBook(book *pricing.Book) { s.priceBook = book }

func (s *ModelService) pricesChanged() { s.priceBook.Invalidate() }

// NewModelService 创建统一模型服务
func NewModelService(
	modelRepo *repository.ModelRepository,
	modelConfigRepo *repository.ChannelModelConfigRepository,
	catalogRepo *repository.ModelCatalogRepository,
	accessTokenRepo *repository.AccessTokenRepository,
	logger *slog.Logger,
) *ModelService {
	return &ModelService{
		modelRepo:       modelRepo,
		modelConfigRepo: modelConfigRepo,
		catalogRepo:     catalogRepo,
		accessTokenRepo: accessTokenRepo,
		logger:          logger,
	}
}

// SaveModelRequest 创建/更新统一模型请求。
//
// 更新为整体替换语义：未传字段按零值保存，便于清空备注、价格等信息。
// AutoSync 为 nil 时创建默认开启、更新保持原值。
type SaveModelRequest struct {
	Name      string  `json:"name" binding:"required,min=1,max=100"`
	Vendor    string  `json:"vendor" binding:"omitempty,max=64"`
	Remark    string  `json:"remark" binding:"omitempty,max=500"`
	CatalogID *string `json:"catalog_id" binding:"omitempty,max=200"`
	AutoSync  *bool   `json:"auto_sync"`
	models.ModelSpec
}

func normalizeSpec(spec models.ModelSpec) models.ModelSpec {
	spec.DisplayName = strings.TrimSpace(spec.DisplayName)
	spec.Family = strings.TrimSpace(spec.Family)
	spec.Knowledge = strings.TrimSpace(spec.Knowledge)
	spec.ReleaseDate = strings.TrimSpace(spec.ReleaseDate)
	if spec.InputModalities == nil {
		spec.InputModalities = models.StringList{}
	}
	if spec.OutputModalities == nil {
		spec.OutputModalities = models.StringList{}
	}
	if spec.ContextWindow < 0 {
		spec.ContextWindow = 0
	}
	if spec.MaxOutput < 0 {
		spec.MaxOutput = 0
	}
	for _, price := range []**float64{&spec.InputPrice, &spec.OutputPrice, &spec.CacheReadPrice, &spec.CacheWritePrice} {
		if *price != nil && **price < 0 {
			*price = nil
		}
	}
	return spec
}

// applyCatalog 处理模型库关联：显式指定 catalog_id 时校验存在；
// 开启自动同步时用模型库数据覆盖元数据（未指定关联则按名称自动匹配）。
func (s *ModelService) applyCatalog(ctx context.Context, model *models.Model) error {
	if model.CatalogID != nil && strings.TrimSpace(*model.CatalogID) == "" {
		model.CatalogID = nil
	}
	var entry *models.ModelCatalogEntry
	if model.CatalogID != nil {
		found, err := s.catalogRepo.FindByID(ctx, strings.TrimSpace(*model.CatalogID))
		if err != nil {
			return err
		}
		if found == nil {
			return ErrCatalogEntryMissing
		}
		entry = found
	} else if model.AutoSync {
		entries, err := s.catalogRepo.All(ctx)
		if err != nil {
			return err
		}
		entry = modelcatalog.NewIndex(entries).Match(model.Name, model.Vendor, nil)
	}
	if entry == nil {
		return nil
	}
	id := entry.ID
	model.CatalogID = &id
	if model.AutoSync {
		modelcatalog.ApplyEntry(model, entry)
		now := time.Now()
		model.SyncedAt = &now
	}
	return nil
}

// Create 创建统一模型
func (s *ModelService) Create(ctx context.Context, req SaveModelRequest) (*models.Model, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, ErrInvalidInput
	}

	exists, err := s.modelRepo.ExistsByName(ctx, name)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, ErrModelNameExists
	}

	model := &models.Model{
		Name:      name,
		Vendor:    strings.ToLower(strings.TrimSpace(req.Vendor)),
		Remark:    strings.TrimSpace(req.Remark),
		ModelSpec: normalizeSpec(req.ModelSpec),
		Source:    models.ModelSourceManual,
		CatalogID: req.CatalogID,
		AutoSync:  req.AutoSync == nil || *req.AutoSync,
	}
	if err := s.applyCatalog(ctx, model); err != nil {
		return nil, err
	}

	if err := s.modelRepo.Create(ctx, model); err != nil {
		return nil, err
	}
	s.pricesChanged()

	s.logger.Info("模型已创建",
		slog.Uint64("id", uint64(model.ID)),
		slog.String("name", model.Name),
		slog.Bool("catalog_linked", model.CatalogID != nil),
	)

	return model, nil
}

// Update 更新统一模型（名称变更会级联到渠道模型配置与令牌白名单）
func (s *ModelService) Update(ctx context.Context, id uint, req SaveModelRequest) (*models.Model, error) {
	model, err := s.modelRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if model == nil {
		return nil, ErrModelNotFound
	}

	oldName := model.Name
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, ErrInvalidInput
	}
	if name != model.Name {
		exists, err := s.modelRepo.ExistsByName(ctx, name, id)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, ErrModelNameExists
		}
		model.Name = name
	}

	model.Vendor = strings.ToLower(strings.TrimSpace(req.Vendor))
	model.Remark = strings.TrimSpace(req.Remark)
	model.ModelSpec = normalizeSpec(req.ModelSpec)
	model.CatalogID = req.CatalogID
	if req.AutoSync != nil {
		model.AutoSync = *req.AutoSync
	}
	if err := s.applyCatalog(ctx, model); err != nil {
		return nil, err
	}

	if err := s.modelRepo.UpdateWithRename(ctx, model, oldName); err != nil {
		return nil, err
	}
	if oldName != model.Name {
		s.accessTokenRepo.InvalidateCache()
	}
	s.pricesChanged()

	s.logger.Info("模型已更新",
		slog.Uint64("id", uint64(model.ID)),
		slog.String("name", model.Name),
		slog.String("old_name", oldName),
	)

	return model, nil
}

// Delete 删除统一模型
func (s *ModelService) Delete(ctx context.Context, id uint) error {
	model, err := s.modelRepo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if model == nil {
		return ErrModelNotFound
	}

	configs, err := s.modelConfigRepo.FindByModelNameWithChannel(ctx, model.Name)
	if err != nil {
		return err
	}
	if len(configs) > 0 {
		return &ModelInUseError{Channels: channelNames(configs)}
	}

	if err := s.modelRepo.Delete(ctx, id); err != nil {
		return err
	}
	s.pricesChanged()

	s.logger.Info("模型已删除",
		slog.Uint64("id", uint64(id)),
		slog.String("name", model.Name),
	)

	return nil
}

// ModelInUseError 模型仍被渠道引用，携带引用它的渠道名
type ModelInUseError struct {
	Channels []string
}

func (e *ModelInUseError) Error() string {
	return ErrModelInUse.Error() + ": " + strings.Join(e.Channels, ", ")
}

// Unwrap 支持 errors.Is(err, ErrModelInUse)
func (e *ModelInUseError) Unwrap() error { return ErrModelInUse }

func channelNames(configs []*models.ChannelModelConfig) []string {
	names := make([]string, 0, len(configs))
	seen := make(map[uint]bool, len(configs))
	for _, config := range configs {
		if seen[config.ChannelID] || config.Channel == nil {
			continue
		}
		seen[config.ChannelID] = true
		names = append(names, config.Channel.Name)
	}
	return names
}

// ImportResult 从模型库导入的结果
type ImportResult struct {
	Created []models.Model `json:"created"`
	Skipped []string       `json:"skipped"`
}

// ImportFromCatalog 从模型库批量导入统一模型；同名模型已存在时跳过。
func (s *ModelService) ImportFromCatalog(ctx context.Context, catalogIDs []string, autoSync bool) (*ImportResult, error) {
	entries, err := s.catalogRepo.FindByIDs(ctx, catalogIDs)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.ModelID)
	}
	existing, err := s.modelRepo.ExistingNames(ctx, names)
	if err != nil {
		return nil, err
	}

	result := &ImportResult{Created: []models.Model{}, Skipped: []string{}}
	now := time.Now()
	for i := range entries {
		entry := &entries[i]
		key := strings.ToLower(entry.ModelID)
		if existing[key] {
			result.Skipped = append(result.Skipped, entry.ModelID)
			continue
		}
		model := &models.Model{
			Name:     entry.ModelID,
			Source:   models.ModelSourceCatalog,
			AutoSync: autoSync,
			SyncedAt: &now,
		}
		modelcatalog.ApplyEntry(model, entry)
		if err := s.modelRepo.Create(ctx, model); err != nil {
			return result, err
		}
		existing[key] = true
		result.Created = append(result.Created, *model)
	}

	s.pricesChanged()
	s.logger.Info("已从模型库导入模型",
		slog.Int("created", len(result.Created)),
		slog.Int("skipped", len(result.Skipped)),
	)
	return result, nil
}

// List 查询统一模型列表（管理后台用，返回所有模型）
func (s *ModelService) List(ctx context.Context) ([]models.Model, error) {
	return s.modelRepo.List(ctx)
}

// ModelListRequest 模型列表请求
type ModelListRequest struct {
	Page       int    `form:"page" binding:"omitempty,min=1"`
	PageSize   int    `form:"page_size" binding:"omitempty,min=1,max=1000"`
	Name       string `form:"name" binding:"omitempty,max=100"`
	Vendor     string `form:"vendor" binding:"omitempty,max=64"`
	Capability string `form:"capability" binding:"omitempty,oneof=reasoning tool_call structured_output attachment vision image_output open_weights"`
	Source     string `form:"source" binding:"omitempty,oneof=manual catalog"`
	SortBy     string `form:"sort_by" binding:"omitempty,oneof=id name vendor context_window input_price output_price created_at"`
	SortOrder  string `form:"sort_order" binding:"omitempty,oneof=asc desc"`
}

// ModelListResponse 模型列表响应
type ModelListResponse struct {
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	Items    []ModelListItem `json:"items"`
}

// ModelListItem 模型列表项（嵌入原模型 + 扩展统计）
type ModelListItem struct {
	models.Model
	// ChannelCount 全部关联渠道数（含已停用）；ActiveChannelCount 为渠道与模型配置均启用的数量
	ChannelCount       int64 `json:"channel_count"`
	ActiveChannelCount int64 `json:"active_channel_count"`
	// Available 当前是否可被调用（有启用渠道、可用密钥且未熔断），即是否出现在 /v1/models
	Available bool `json:"available"`
}

// ListWithFilter 分页查询模型列表（带过滤和排序）
func (s *ModelService) ListWithFilter(ctx context.Context, req ModelListRequest) (*ModelListResponse, error) {
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	offset := (req.Page - 1) * req.PageSize

	filter := &repository.ModelFilter{
		Name:       strings.TrimSpace(req.Name),
		Vendor:     req.Vendor,
		Capability: req.Capability,
		Source:     req.Source,
	}

	var sortOpts *repository.ModelSortOptions
	if req.SortBy != "" {
		sortOpts = &repository.ModelSortOptions{Field: req.SortBy, Direction: req.SortOrder}
		if sortOpts.Direction == "" {
			sortOpts.Direction = "asc"
		}
	}

	modelList, total, err := s.modelRepo.ListWithFilter(ctx, offset, req.PageSize, filter, sortOpts)
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(modelList))
	for _, m := range modelList {
		names = append(names, m.Name)
	}
	counts, err := s.modelConfigRepo.CountChannelsByModels(ctx, names)
	if err != nil {
		s.logger.Warn("聚合模型渠道数失败",
			slog.String("error", err.Error()),
		)
		counts = map[string]repository.ModelChannelCount{}
	}

	available := map[string]bool{}
	if s.availability != nil {
		if available, err = s.availability.AvailableNames(ctx, ""); err != nil {
			s.logger.Warn("计算模型可用性失败", slog.String("error", err.Error()))
			available = map[string]bool{}
		}
	}

	items := make([]ModelListItem, 0, len(modelList))
	for _, m := range modelList {
		items = append(items, ModelListItem{
			Model:              m,
			ChannelCount:       counts[m.Name].Total,
			ActiveChannelCount: counts[m.Name].Active,
			Available:          available[m.Name],
		})
	}

	return &ModelListResponse{
		Total:    total,
		Page:     req.Page,
		PageSize: req.PageSize,
		Items:    items,
	}, nil
}

// ExistingNames 返回给定名称中已存在的统一模型名（小写）
func (s *ModelService) ExistingNames(ctx context.Context, names []string) (map[string]bool, error) {
	return s.modelRepo.ExistingNames(ctx, names)
}

// Stats 统一模型概览
func (s *ModelService) Stats(ctx context.Context) (*repository.ModelStats, error) {
	return s.modelRepo.Stats(ctx)
}

// VendorOption 厂商选项
type VendorOption struct {
	Vendor       string `json:"vendor"`
	VendorName   string `json:"vendor_name"`
	ModelCount   int64  `json:"model_count"`
	CatalogCount int64  `json:"catalog_count"`
}

// Vendors 合并模型库厂商与统一模型中使用的厂商
func (s *ModelService) Vendors(ctx context.Context) ([]VendorOption, error) {
	catalogVendors, err := s.catalogRepo.Vendors(ctx)
	if err != nil {
		return nil, err
	}
	modelVendors, err := s.modelRepo.CountByVendor(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]VendorOption, 0, len(catalogVendors)+len(modelVendors))
	position := make(map[string]int, len(catalogVendors))
	for _, v := range catalogVendors {
		position[v.Vendor] = len(options)
		options = append(options, VendorOption{Vendor: v.Vendor, VendorName: v.VendorName, CatalogCount: v.Count})
	}
	for _, v := range modelVendors {
		if v.Vendor == "" {
			continue
		}
		if i, ok := position[v.Vendor]; ok {
			options[i].ModelCount = v.Count
			continue
		}
		options = append(options, VendorOption{Vendor: v.Vendor, VendorName: v.Vendor, ModelCount: v.Count})
	}
	return options, nil
}

// EnsureModels 为尚不存在的统一模型建档，返回新建的名称。
// 能在模型库中唯一匹配的使用模型库元数据，否则只记录名称，后续同步时继续尝试匹配。
func (s *ModelService) EnsureModels(ctx context.Context, names []string) ([]string, error) {
	created := []string{}
	existing, err := s.modelRepo.ExistingNames(ctx, names)
	if err != nil {
		return created, err
	}
	missing := make([]string, 0, len(names))
	for _, name := range names {
		if name = strings.TrimSpace(name); name == "" || existing[strings.ToLower(name)] {
			continue
		}
		existing[strings.ToLower(name)] = true
		missing = append(missing, name)
	}
	if len(missing) == 0 {
		return created, nil
	}
	entries, err := s.catalogRepo.All(ctx)
	if err != nil {
		return created, err
	}
	index := modelcatalog.NewIndex(entries)
	now := time.Now()
	for _, name := range missing {
		model := &models.Model{Name: name, ModelSpec: normalizeSpec(models.ModelSpec{}), Source: models.ModelSourceManual, AutoSync: true}
		if entry := index.Match(name, "", nil); entry != nil {
			id := entry.ID
			model.CatalogID = &id
			modelcatalog.ApplyEntry(model, entry)
			model.SyncedAt = &now
		}
		if err := s.modelRepo.Create(ctx, model); err != nil {
			return created, err
		}
		created = append(created, name)
	}
	s.pricesChanged()
	s.logger.Info("已自动创建统一模型", slog.Int("count", len(created)))
	return created, nil
}

// FindByID 根据 ID 查询统一模型
func (s *ModelService) FindByID(ctx context.Context, id uint) (*models.Model, error) {
	return s.modelRepo.FindByID(ctx, id)
}
