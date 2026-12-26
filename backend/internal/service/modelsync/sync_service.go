package modelsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	configservice "github.com/yangshoulai/hydra/internal/service/config"
	"github.com/yangshoulai/hydra/internal/service/upstreamhttp"
)

// SyncService 模型同步服务
type SyncService struct {
	logger          *slog.Logger
	channelRepo     *repository.ChannelRepository
	modelConfigRepo *repository.ChannelModelConfigRepository
	channelKeyRepo  *repository.ChannelKeyRepository
	settingService  *configservice.SettingService
	httpClient      *upstreamhttp.HTTPClient
	breakerRemover  BreakerRemover
	modelRegistrar  ModelRegistrar
}

// NewSyncService 创建模型同步服务
func NewSyncService(
	logger *slog.Logger,
	channelRepo *repository.ChannelRepository,
	modelConfigRepo *repository.ChannelModelConfigRepository,
	channelKeyRepo *repository.ChannelKeyRepository,
	settingService *configservice.SettingService,
	httpClient *upstreamhttp.HTTPClient,
) *SyncService {
	if httpClient == nil {
		httpClient = upstreamhttp.NewHTTPClient(upstreamhttp.DefaultHTTPClientConfig(), logger)
	}
	return &SyncService{
		logger:          logger,
		channelRepo:     channelRepo,
		modelConfigRepo: modelConfigRepo,
		channelKeyRepo:  channelKeyRepo,
		settingService:  settingService,
		httpClient:      httpClient,
	}
}

// SyncResult 同步结果
type SyncResult struct {
	Success        bool      `json:"success"`
	Message        string    `json:"message"`
	ChannelID      uint      `json:"channel_id"`
	ChannelName    string    `json:"channel_name"`
	FetchedAt      time.Time `json:"fetched_at"`
	UpstreamModels []string  `json:"upstream_models"`
	Diff           *SyncDiff `json:"diff"`
}

// SyncChannelModels 同步渠道模型
func (s *SyncService) SyncChannelModels(ctx context.Context, channel *models.Channel) (*SyncResult, error) {
	// 调用上游 /v1/models 接口
	upstreamModels, err := s.fetchUpstreamModels(ctx, channel)
	if err != nil {
		s.logger.Error("查询渠道模型列表异常",
			slog.Uint64("channel_id", uint64(channel.ID)),
			slog.String("channel_name", channel.Name),
			slog.String("error", err.Error()),
		)
		return nil, fmt.Errorf("获取上游模型列表失败：%w", err)
	}
	// 获取本地模型配置
	localConfigs, err := s.modelConfigRepo.FindByChannelID(ctx, channel.ID)
	if err != nil {
		s.logger.Error("查询本地渠道模型配置异常",
			slog.Uint64("channel_id", uint64(channel.ID)),
			slog.String("channel_name", channel.Name),
			slog.String("error", err.Error()),
		)
		return nil, fmt.Errorf("查询渠道模型配置失败：%w", err)
	}

	// 计算差异
	diff := calculateDiff(upstreamModels, localConfigs)

	result := &SyncResult{
		Success:        true,
		Message:        "已获取上游模型列表",
		ChannelID:      channel.ID,
		ChannelName:    channel.Name,
		FetchedAt:      time.Now(),
		UpstreamModels: upstreamModels,
		Diff:           diff,
	}

	s.logger.Debug("渠道模型同步完成",
		slog.Uint64("channel_id", uint64(channel.ID)),
		slog.String("channel_name", channel.Name),
		slog.Int("upstream_count", diff.TotalUpstreamModels),
		slog.Int("local_count", diff.TotalLocalModels),
		slog.Int("added", diff.AddedCount),
		slog.Int("removed", diff.RemovedCount),
		slog.Int("existing", diff.ExistingCount),
	)

	return result, nil
}

const (
	maxSyncKeys          = 10 // 参与查询的密钥数量上限
	maxModelListBytes    = 16 << 20
	maxModelListErrRunes = 300
)

// fetchUpstreamModels 用渠道的每个启用密钥查询模型列表并取并集：不同密钥的可见模型可能不同
func (s *SyncService) fetchUpstreamModels(ctx context.Context, channel *models.Channel) ([]string, error) {
	keys, err := s.channelKeyRepo.FindActiveByChannelID(ctx, channel.ID)
	if err != nil {
		return nil, fmt.Errorf("查询渠道密钥失败: %w", err)
	}
	apiKeys := make([]string, 0, min(len(keys), maxSyncKeys))
	for _, key := range keys {
		if len(apiKeys) == maxSyncKeys {
			break
		}
		apiKeys = append(apiKeys, key.ChannelKeyValue)
	}
	if len(apiKeys) == 0 {
		apiKeys = append(apiKeys, "") // 本地部署的上游可能不需要密钥
	}

	type fetchResult struct {
		models []string
		err    error
	}
	results := make([]fetchResult, len(apiKeys))
	var wg sync.WaitGroup
	for i, apiKey := range apiKeys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i].models, results[i].err = s.fetchUpstreamModelsByKey(ctx, channel, apiKey)
		}()
	}
	wg.Wait()

	seen := make(map[string]struct{})
	merged := make([]string, 0)
	succeeded := false
	var lastErr error
	for _, result := range results {
		if result.err != nil {
			lastErr = result.err
			s.logger.Warn("查询上游模型列表失败",
				slog.Uint64("channel_id", uint64(channel.ID)),
				slog.String("channel_name", channel.Name),
				slog.String("error", result.err.Error()),
			)
			continue
		}
		succeeded = true
		for _, name := range result.models {
			if _, exists := seen[name]; !exists && name != "" {
				seen[name] = struct{}{}
				merged = append(merged, name)
			}
		}
	}
	if !succeeded {
		return nil, lastErr
	}
	sort.Strings(merged)
	return merged, nil
}

func (s *SyncService) fetchUpstreamModelsByKey(ctx context.Context, channel *models.Channel, apiKey string) ([]string, error) {
	names, status, err := s.requestModelList(ctx, channel, apiKey, false)
	// Anthropic 官方接口只接受 x-api-key 与版本头；仅在标准方式被拒绝时改用，避免影响其它兼容上游
	if err != nil && apiKey != "" && (status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden) {
		if retried, _, retryErr := s.requestModelList(ctx, channel, apiKey, true); retryErr == nil {
			return retried, nil
		}
	}
	return names, err
}

func (s *SyncService) requestModelList(ctx context.Context, channel *models.Channel, apiKey string, anthropic bool) ([]string, int, error) {
	url := endpoint.JoinURL(channel.BaseURL, "/v1/models")
	if anthropic {
		url += "?limit=1000"
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("渠道地址无效: %w", err)
	}
	upstreamhttp.ApplyJSONHeaders(req, s.getModelTestUserAgent(ctx))
	switch {
	case apiKey == "":
	case anthropic:
		req.Header.Set("X-Api-Key", apiKey)
		req.Header.Set("Anthropic-Version", "2023-06-01")
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := s.httpClient.DoWithProxy(req, "", channel.UseProxy)
	if err != nil {
		return nil, 0, fmt.Errorf("无法连接上游: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxModelListBytes))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("读取上游响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		detail := string(body)
		if parsed, ok := endpoint.ParseUpstreamError(body); ok {
			detail = parsed.Message
		}
		if runes := []rune(strings.TrimSpace(detail)); len(runes) > maxModelListErrRunes {
			detail = string(runes[:maxModelListErrRunes]) + "…"
		}
		return nil, resp.StatusCode, fmt.Errorf("上游返回 HTTP %d：%s", resp.StatusCode, strings.TrimSpace(detail))
	}
	names, err := parseModelList(body)
	return names, resp.StatusCode, err
}

// parseModelList 解析模型列表：标准格式为 {"data":[{"id":...}]}，部分上游直接返回数组或使用 models 字段
func parseModelList(body []byte) ([]string, error) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	var wrapped struct {
		Data   []item `json:"data"`
		Models []item `json:"models"`
	}
	items := []item{}
	if err := json.Unmarshal(body, &wrapped); err == nil {
		items = append(wrapped.Data, wrapped.Models...)
		if wrapped.Data == nil && wrapped.Models == nil {
			return nil, errors.New("上游响应中没有模型列表，请确认渠道地址是否正确")
		}
	} else if err := json.Unmarshal(body, &items); err != nil {
		return nil, errors.New("上游没有返回 JSON 格式的模型列表，请确认渠道地址是否正确")
	}
	names := make([]string, 0, len(items))
	for _, entry := range items {
		if name := firstNonEmpty(entry.ID, entry.Name); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

func (s *SyncService) getModelTestUserAgent(ctx context.Context) string {
	if s.settingService == nil {
		return models.DefaultModelTestUserAgent
	}
	return s.settingService.GetModelTestUserAgent(ctx)
}

// GetChannel 获取渠道信息
func (s *SyncService) GetChannel(ctx context.Context, channelID uint) (*models.Channel, error) {
	return s.channelRepo.FindByID(ctx, channelID)
}

// fetchTimeout 单次拉取上游模型列表的时限
const fetchTimeout = 30 * time.Second
