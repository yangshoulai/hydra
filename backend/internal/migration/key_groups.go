package migration

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/gorm"
)

const defaultKeyGroup = "Default"

type legacyKey struct {
	ID              uint
	ChannelID       uint
	ChannelKeyGroup string
}

type legacyConfig struct {
	ID        uint
	ChannelID uint
	KeyGroups string
}

// migrateKeyGroups 取消密钥分组：同一渠道的全部启用密钥都可服务该渠道的所有模型。
//
// 旧数据中若不同模型使用不同分组的密钥，直接合并会让请求落到不支持该模型的密钥上，
// 因此按分组把渠道拆分为多个渠道，保持原有「模型 ↔ 密钥」对应关系；只用到一组密钥的渠道不变。
// 旧列 channel_keys.channel_key_group 与 channel_model_configs.key_groups 保留不删，便于回滚。
func migrateKeyGroups(tx *gorm.DB) error {
	if !tx.Migrator().HasColumn("channel_keys", "channel_key_group") || !tx.Migrator().HasColumn("channel_model_configs", "key_groups") {
		return nil
	}
	var keys []legacyKey
	if err := tx.Raw("SELECT id, channel_id, channel_key_group FROM channel_keys ORDER BY id").Scan(&keys).Error; err != nil {
		return err
	}
	var configs []legacyConfig
	if err := tx.Raw("SELECT id, channel_id, COALESCE(key_groups, '') AS key_groups FROM channel_model_configs ORDER BY id").Scan(&configs).Error; err != nil {
		return err
	}
	keysByChannel := map[uint][]legacyKey{}
	for _, key := range keys {
		key.ChannelKeyGroup = normalizeLegacyGroup(key.ChannelKeyGroup)
		keysByChannel[key.ChannelID] = append(keysByChannel[key.ChannelID], key)
	}
	configsByChannel := map[uint][]legacyConfig{}
	for _, config := range configs {
		configsByChannel[config.ChannelID] = append(configsByChannel[config.ChannelID], config)
	}
	for channelID, channelKeys := range keysByChannel {
		if err := splitChannelByGroups(tx, channelID, channelKeys, configsByChannel[channelID]); err != nil {
			return fmt.Errorf("拆分渠道 %d 失败: %w", channelID, err)
		}
	}
	return nil
}

func normalizeLegacyGroup(group string) string {
	if group = strings.TrimSpace(group); group != "" {
		return group
	}
	return defaultKeyGroup
}

func parseLegacyGroups(raw string) map[string]bool {
	var groups []string
	_ = json.Unmarshal([]byte(raw), &groups)
	set := map[string]bool{}
	for _, group := range groups {
		if strings.TrimSpace(group) != "" {
			set[normalizeLegacyGroup(group)] = true
		}
	}
	if len(set) == 0 {
		set[defaultKeyGroup] = true
	}
	return set
}

func splitChannelByGroups(tx *gorm.DB, channelID uint, keys []legacyKey, configs []legacyConfig) error {
	keyGroups := map[string][]uint{}
	for _, key := range keys {
		keyGroups[key.ChannelKeyGroup] = append(keyGroups[key.ChannelKeyGroup], key.ID)
	}
	if len(keyGroups) < 2 || len(configs) == 0 {
		return nil
	}
	configGroups := make(map[uint]map[string]bool, len(configs))
	uniform := true
	for _, config := range configs {
		groups := parseLegacyGroups(config.KeyGroups)
		configGroups[config.ID] = groups
		for group := range keyGroups {
			uniform = uniform && groups[group]
		}
	}
	if uniform {
		return nil // 每个模型都能使用全部密钥，合并后行为不变
	}

	var channel models.Channel
	if err := tx.First(&channel, channelID).Error; err != nil {
		return err
	}
	names := make([]string, 0, len(keyGroups))
	for group := range keyGroups {
		names = append(names, group)
	}
	sort.Slice(names, func(i, j int) bool {
		// Default 分组留在原渠道
		if (names[i] == defaultKeyGroup) != (names[j] == defaultKeyGroup) {
			return names[i] == defaultKeyGroup
		}
		return names[i] < names[j]
	})

	for _, group := range names[1:] {
		clone := channel
		clone.ID = 0
		clone.ChannelKeys, clone.ModelConfigs = nil, nil
		clone.Name = uniqueChannelName(tx, channel.Name+" - "+group)
		clone.Description = strings.TrimSpace(channel.Description + "（由密钥分组 " + group + " 拆分）")
		if err := tx.Create(&clone).Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE channel_keys SET channel_id = ? WHERE id IN ?", clone.ID, keyGroups[group]).Error; err != nil {
			return err
		}
		for _, config := range configs {
			if !configGroups[config.ID][group] {
				continue
			}
			if err := copyModelConfig(tx, config.ID, clone.ID); err != nil {
				return err
			}
		}
	}
	// 原渠道移除已随其它分组迁出的模型；没有匹配任何分组的配置原样保留
	for _, config := range configs {
		moved := false
		for _, group := range names[1:] {
			moved = moved || configGroups[config.ID][group]
		}
		if configGroups[config.ID][names[0]] || !moved {
			continue
		}
		if err := tx.Where("channel_model_config_id = ?", config.ID).Delete(&models.ChannelModelConfigEndpointType{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&models.ChannelModelConfig{}, config.ID).Error; err != nil {
			return err
		}
	}
	return nil
}

func copyModelConfig(tx *gorm.DB, configID, channelID uint) error {
	var config models.ChannelModelConfig
	if err := tx.First(&config, configID).Error; err != nil {
		return err
	}
	config.ID = 0
	config.ChannelID = channelID
	config.PromptTokens, config.CompletionTokens = 0, 0
	config.EndpointTypeRows = nil
	if err := tx.Create(&config).Error; err != nil {
		return err
	}
	return tx.Exec(`INSERT INTO channel_model_config_endpoint_types (created_at, updated_at, channel_model_config_id, endpoint_type)
SELECT created_at, updated_at, ?, endpoint_type FROM channel_model_config_endpoint_types WHERE channel_model_config_id = ?`, config.ID, configID).Error
}

func uniqueChannelName(tx *gorm.DB, base string) string {
	name := base
	for i := 2; ; i++ {
		var count int64
		tx.Model(&models.Channel{}).Where("name = ?", name).Count(&count)
		if count == 0 {
			return name
		}
		name = fmt.Sprintf("%s %d", base, i)
	}
}
