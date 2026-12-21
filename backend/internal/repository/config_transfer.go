package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/gorm"
)

// ConfigTransferRepository 渠道克隆与配置导入导出
type ConfigTransferRepository struct {
	db *gorm.DB
}

// NewConfigTransferRepository 创建配置迁移仓储
func NewConfigTransferRepository(db *gorm.DB) *ConfigTransferRepository {
	return &ConfigTransferRepository{db: db}
}

// ConfigBundleVersion 导出文件格式版本
const ConfigBundleVersion = 1

// ConfigBundle 可移植的配置包（不含 ID、时间戳、用量统计）
type ConfigBundle struct {
	Version    int                 `json:"version"`
	ExportedAt time.Time           `json:"exported_at"`
	Secrets    bool                `json:"secrets"`
	Channels   []ChannelBundle     `json:"channels"`
	Models     []ModelBundle       `json:"models"`
	Tokens     []AccessTokenBundle `json:"tokens"`
}

// ChannelBundle 渠道及其模型配置、密钥
type ChannelBundle struct {
	Name                 string              `json:"name"`
	BaseURL              string              `json:"base_url"`
	UseProxy             bool                `json:"use_proxy"`
	Weight               int                 `json:"weight"`
	Status               string              `json:"status"`
	Description          string              `json:"description"`
	ProxyHeaderProfileID *string             `json:"proxy_header_profile_id,omitempty"`
	ProxyDefaultHeaders  map[string]string   `json:"proxy_default_headers,omitempty"`
	BodyRules            []models.BodyRule   `json:"body_rules,omitempty"`
	BalanceProvider      string              `json:"balance_provider,omitempty"`
	BalanceThreshold     *float64            `json:"balance_threshold,omitempty"`
	BalanceAutoDisable   bool                `json:"balance_auto_disable,omitempty"`
	ModelConfigs         []ModelConfigBundle `json:"model_configs"`
	Keys                 []KeyBundle         `json:"keys,omitempty"`
}

// ModelConfigBundle 渠道模型配置
type ModelConfigBundle struct {
	Model         string            `json:"model"`
	ChannelModel  string            `json:"channel_model"`
	Weight        int               `json:"weight"`
	Priority      int               `json:"priority"`
	Status        string            `json:"status"`
	EndpointTypes []string          `json:"endpoint_types"`
	KeyGroups     []string          `json:"key_groups"`
	ProtocolMap   map[string]string `json:"protocol_map,omitempty"`
	TestPrompt    string            `json:"test_prompt,omitempty"`
	Remark        string            `json:"remark,omitempty"`
}

// KeyBundle 渠道密钥（仅在包含敏感信息时导出）
type KeyBundle struct {
	Value  string `json:"value"`
	Status string `json:"status"`
	Group  string `json:"group"`
	Remark string `json:"remark,omitempty"`
}

// ModelBundle 统一模型
type ModelBundle struct {
	Name      string           `json:"name"`
	Vendor    string           `json:"vendor"`
	Remark    string           `json:"remark,omitempty"`
	Spec      models.ModelSpec `json:"spec"`
	Source    string           `json:"source"`
	CatalogID *string          `json:"catalog_id,omitempty"`
	AutoSync  bool             `json:"auto_sync"`
}

// AccessTokenBundle 访问令牌（令牌值仅在包含敏感信息时导出）
type AccessTokenBundle struct {
	Name           string     `json:"name"`
	Token          string     `json:"token,omitempty"`
	Status         string     `json:"status"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	AllowedModels  []string   `json:"allowed_models,omitempty"`
	BudgetUSD      *float64   `json:"budget_usd,omitempty"`
	BudgetPeriod   string     `json:"budget_period,omitempty"`
	RPMLimit       int        `json:"rpm_limit,omitempty"`
	TPMLimit       int        `json:"tpm_limit,omitempty"`
	MaxConcurrency int        `json:"max_concurrency,omitempty"`
}

// ImportReport 导入结果
type ImportReport struct {
	ChannelsCreated int      `json:"channels_created"`
	ChannelsSkipped []string `json:"channels_skipped"`
	ModelsCreated   int      `json:"models_created"`
	ModelsSkipped   int      `json:"models_skipped"`
	TokensCreated   int      `json:"tokens_created"`
	TokensSkipped   []string `json:"tokens_skipped"`
	KeysCreated     int      `json:"keys_created"`
}

// Export 导出全部渠道、模型与令牌；includeSecrets 为 false 时不含密钥与令牌值
func (r *ConfigTransferRepository) Export(ctx context.Context, includeSecrets bool) (*ConfigBundle, error) {
	db := r.db.WithContext(ctx)
	bundle := &ConfigBundle{Version: ConfigBundleVersion, ExportedAt: time.Now().UTC(), Secrets: includeSecrets,
		Channels: []ChannelBundle{}, Models: []ModelBundle{}, Tokens: []AccessTokenBundle{}}

	var channels []models.Channel
	if err := db.Preload("ChannelKeys").Preload("ModelConfigs").Order("id").Find(&channels).Error; err != nil {
		return nil, err
	}
	for _, channel := range channels {
		item := channelToBundle(channel)
		if includeSecrets {
			for _, key := range channel.ChannelKeys {
				item.Keys = append(item.Keys, KeyBundle{Value: key.ChannelKeyValue, Status: key.Status, Group: key.ChannelKeyGroup, Remark: key.Remark})
			}
		}
		bundle.Channels = append(bundle.Channels, item)
	}

	var modelRows []models.Model
	if err := db.Order("id").Find(&modelRows).Error; err != nil {
		return nil, err
	}
	for _, m := range modelRows {
		bundle.Models = append(bundle.Models, ModelBundle{Name: m.Name, Vendor: m.Vendor, Remark: m.Remark, Spec: m.ModelSpec,
			Source: m.Source, CatalogID: m.CatalogID, AutoSync: m.AutoSync})
	}

	var tokens []models.AccessToken
	if err := db.Order("id").Find(&tokens).Error; err != nil {
		return nil, err
	}
	for _, t := range tokens {
		item := AccessTokenBundle{Name: t.Name, Status: t.Status, ExpiresAt: t.ExpiresAt, AllowedModels: []string(t.AllowedModels),
			BudgetUSD: t.BudgetUSD, BudgetPeriod: t.BudgetPeriod, RPMLimit: t.RPMLimit, TPMLimit: t.TPMLimit, MaxConcurrency: t.MaxConcurrency}
		if includeSecrets {
			item.Token = t.Token
		}
		bundle.Tokens = append(bundle.Tokens, item)
	}
	return bundle, nil
}

func channelToBundle(channel models.Channel) ChannelBundle {
	item := ChannelBundle{
		Name: channel.Name, BaseURL: channel.BaseURL, UseProxy: channel.UseProxy, Weight: channel.Weight, Status: channel.Status,
		Description: channel.Description, ProxyHeaderProfileID: channel.ProxyHeaderProfileID, ProxyDefaultHeaders: channel.ProxyDefaultHeaders,
		BodyRules: channel.BodyRules, BalanceProvider: channel.BalanceProvider, BalanceThreshold: channel.BalanceThreshold,
		BalanceAutoDisable: channel.BalanceAutoDisable, ModelConfigs: []ModelConfigBundle{},
	}
	for _, cfg := range channel.ModelConfigs {
		item.ModelConfigs = append(item.ModelConfigs, ModelConfigBundle{
			Model: cfg.Model, ChannelModel: cfg.ChannelModel, Weight: cfg.Weight, Priority: cfg.Priority, Status: cfg.Status,
			EndpointTypes: models.NormalizeEndpointTypes(cfg.EndpointTypes), KeyGroups: []string(cfg.KeyGroups),
			ProtocolMap: cfg.ProtocolMap, TestPrompt: cfg.TestPrompt, Remark: cfg.Remark,
		})
	}
	return item
}

// ErrImportInvalid 导入内容校验失败
var ErrImportInvalid = errors.New("配置包内容无效")

// Import 在单个事务内导入配置包：按名称合并，已存在的渠道、模型、令牌跳过不覆盖。
func (r *ConfigTransferRepository) Import(ctx context.Context, bundle *ConfigBundle, hashToken func(string) string, maskToken func(string) string) (*ImportReport, error) {
	if bundle == nil || bundle.Version != ConfigBundleVersion {
		return nil, fmt.Errorf("%w：不支持的版本", ErrImportInvalid)
	}
	report := &ImportReport{ChannelsSkipped: []string{}, TokensSkipped: []string{}}
	// 先整体校验
	seen := map[string]bool{}
	for i, ch := range bundle.Channels {
		name := strings.TrimSpace(ch.Name)
		if name == "" || strings.TrimSpace(ch.BaseURL) == "" {
			return nil, fmt.Errorf("%w：第 %d 个渠道缺少名称或地址", ErrImportInvalid, i+1)
		}
		if seen[name] {
			return nil, fmt.Errorf("%w：渠道 %s 重复", ErrImportInvalid, name)
		}
		seen[name] = true
		if _, err := models.ValidateBodyRules(ch.BodyRules); err != nil {
			return nil, fmt.Errorf("%w：渠道 %s：%v", ErrImportInvalid, name, err)
		}
		upstream := map[string]bool{}
		for _, cfg := range ch.ModelConfigs {
			if strings.TrimSpace(cfg.ChannelModel) == "" {
				return nil, fmt.Errorf("%w：渠道 %s 存在空的上游模型名", ErrImportInvalid, name)
			}
			if upstream[cfg.ChannelModel] {
				return nil, fmt.Errorf("%w：渠道 %s 的上游模型 %s 重复", ErrImportInvalid, name, cfg.ChannelModel)
			}
			upstream[cfg.ChannelModel] = true
		}
	}

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, ch := range bundle.Channels {
			var count int64
			if err := tx.Model(&models.Channel{}).Where("name = ?", strings.TrimSpace(ch.Name)).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				report.ChannelsSkipped = append(report.ChannelsSkipped, ch.Name)
				continue
			}
			channel, err := createChannelFromBundle(tx, ch)
			if err != nil {
				return fmt.Errorf("导入渠道 %s 失败: %w", ch.Name, err)
			}
			for _, key := range ch.Keys {
				if strings.TrimSpace(key.Value) == "" {
					continue
				}
				row := models.ChannelKey{ChannelID: channel.ID, ChannelKeyValue: key.Value, Status: firstNonBlank(key.Status, "active"),
					ChannelKeyGroup: firstNonBlank(key.Group, "Default"), Remark: key.Remark}
				if err := tx.Create(&row).Error; err != nil {
					return fmt.Errorf("导入渠道 %s 的密钥失败: %w", ch.Name, err)
				}
				report.KeysCreated++
			}
			report.ChannelsCreated++
		}

		for _, m := range bundle.Models {
			name := strings.TrimSpace(m.Name)
			if name == "" {
				continue
			}
			var count int64
			if err := tx.Model(&models.Model{}).Where("name = ?", name).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				report.ModelsSkipped++
				continue
			}
			row := models.Model{Name: name, Vendor: m.Vendor, Remark: m.Remark, Source: firstNonBlank(m.Source, models.ModelSourceManual), CatalogID: m.CatalogID, AutoSync: m.AutoSync}
			row.ModelSpec = m.Spec
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("导入模型 %s 失败: %w", name, err)
			}
			report.ModelsCreated++
		}

		for _, t := range bundle.Tokens {
			name := strings.TrimSpace(t.Name)
			if name == "" || t.Token == "" {
				if name != "" {
					report.TokensSkipped = append(report.TokensSkipped, name)
				}
				continue
			}
			var count int64
			if err := tx.Model(&models.AccessToken{}).Where("name = ? OR token_hash = ?", name, hashToken(t.Token)).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				report.TokensSkipped = append(report.TokensSkipped, name)
				continue
			}
			row := models.AccessToken{Name: name, Token: t.Token, TokenHash: hashToken(t.Token), TokenPreview: maskToken(t.Token),
				Status: firstNonBlank(t.Status, "active"), ExpiresAt: t.ExpiresAt, AllowedModels: models.AllowedModels(t.AllowedModels),
				BudgetUSD: t.BudgetUSD, BudgetPeriod: firstNonBlank(t.BudgetPeriod, models.BudgetPeriodTotal),
				RPMLimit: t.RPMLimit, TPMLimit: t.TPMLimit, MaxConcurrency: t.MaxConcurrency}
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("导入令牌 %s 失败: %w", name, err)
			}
			report.TokensCreated++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	touchRouteDataVersion()
	return report, nil
}

// CloneChannel 复制渠道及其模型配置（不复制密钥与用量），新渠道默认停用，补充密钥后再启用。
func (r *ConfigTransferRepository) CloneChannel(ctx context.Context, sourceID uint, newName string) (*models.Channel, error) {
	var created *models.Channel
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var source models.Channel
		if err := tx.Preload("ModelConfigs").First(&source, sourceID).Error; err != nil {
			return err
		}
		bundle := channelToBundle(source)
		bundle.Name = newName
		bundle.Status = "inactive"
		channel, err := createChannelFromBundle(tx, bundle)
		if err != nil {
			return err
		}
		created = channel
		return nil
	})
	if err != nil {
		return nil, err
	}
	touchRouteDataVersion()
	return created, nil
}

func createChannelFromBundle(tx *gorm.DB, ch ChannelBundle) (*models.Channel, error) {
	weight := ch.Weight
	if weight <= 0 {
		weight = 100
	}
	channel := &models.Channel{
		Name: strings.TrimSpace(ch.Name), BaseURL: strings.TrimSpace(ch.BaseURL), UseProxy: ch.UseProxy, Weight: weight,
		Status: firstNonBlank(ch.Status, "active"), Description: ch.Description, ProxyHeaderProfileID: ch.ProxyHeaderProfileID,
		ProxyDefaultHeaders: ch.ProxyDefaultHeaders, BodyRules: ch.BodyRules, BalanceProvider: ch.BalanceProvider,
		BalanceThreshold: ch.BalanceThreshold, BalanceAutoDisable: ch.BalanceAutoDisable,
	}
	if err := tx.Create(channel).Error; err != nil {
		return nil, err
	}
	for _, cfg := range ch.ModelConfigs {
		cfgWeight := cfg.Weight
		if cfgWeight <= 0 {
			cfgWeight = weight
		}
		keyGroups := cfg.KeyGroups
		if len(keyGroups) == 0 {
			keyGroups = []string{"Default"}
		}
		row := &models.ChannelModelConfig{
			ChannelID: channel.ID, Model: firstNonBlank(cfg.Model, cfg.ChannelModel), ChannelModel: cfg.ChannelModel,
			Weight: cfgWeight, Priority: cfg.Priority, Status: firstNonBlank(cfg.Status, "active"),
			EndpointTypes: models.NormalizeEndpointTypes(cfg.EndpointTypes), KeyGroups: models.KeyGroups(keyGroups),
			ProtocolMap: cfg.ProtocolMap, TestPrompt: cfg.TestPrompt, Remark: cfg.Remark,
		}
		if err := tx.Create(row).Error; err != nil {
			return nil, err
		}
		if err := replaceEndpointTypeRows(tx, row.ID, row.EndpointTypes); err != nil {
			return nil, err
		}
	}
	return channel, nil
}

func firstNonBlank(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
