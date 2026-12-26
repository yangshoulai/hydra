package migration

import (
	"path/filepath"
	"sort"
	"testing"

	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openLegacyDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "hydra.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db.AutoMigrate(&models.Channel{}, &models.ChannelKey{}, &models.ChannelModelConfig{}, &models.ChannelModelConfigEndpointType{}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`ALTER TABLE channel_keys ADD COLUMN channel_key_group varchar(100) NOT NULL DEFAULT 'Default'`,
		`ALTER TABLE channel_model_configs ADD COLUMN key_groups text DEFAULT '["Default"]'`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func addLegacyConfig(t *testing.T, db *gorm.DB, channelID uint, name, groups string) {
	t.Helper()
	config := models.ChannelModelConfig{ChannelID: channelID, Model: name, ChannelModel: name, Weight: 70, Status: "active", EndpointTypes: models.EndpointTypes{"OpenAIChatCompletions"}}
	if err := db.Create(&config).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.ChannelModelConfigEndpointType{ChannelModelConfigID: config.ID, EndpointType: "OpenAIChatCompletions"}).Error; err != nil {
		t.Fatal(err)
	}
	db.Exec("UPDATE channel_model_configs SET key_groups = ? WHERE id = ?", groups, config.ID)
}

func addLegacyKey(t *testing.T, db *gorm.DB, channelID uint, value, group string) {
	t.Helper()
	key := models.ChannelKey{ChannelID: channelID, ChannelKeyValue: value, Status: "active"}
	if err := db.Create(&key).Error; err != nil {
		t.Fatal(err)
	}
	db.Exec("UPDATE channel_keys SET channel_key_group = ? WHERE id = ?", group, key.ID)
}

func TestKeyGroupMigrationSplitsMixedChannels(t *testing.T) {
	db := openLegacyDB(t)
	mixed := models.Channel{Name: "mixed", BaseURL: "https://a", Weight: 50, Status: "active"}
	plain := models.Channel{Name: "plain", BaseURL: "https://b", Weight: 50, Status: "active"}
	db.Create(&mixed)
	db.Create(&plain)
	addLegacyKey(t, db, mixed.ID, "k-default", "Default")
	addLegacyKey(t, db, mixed.ID, "k-claude", "claude")
	addLegacyConfig(t, db, mixed.ID, "gpt", `["Default"]`)
	addLegacyConfig(t, db, mixed.ID, "claude", `["claude"]`)
	addLegacyConfig(t, db, mixed.ID, "shared", `["Default","claude"]`)
	addLegacyConfig(t, db, mixed.ID, "orphan", `["missing"]`)
	addLegacyKey(t, db, plain.ID, "k1", "Default")
	addLegacyKey(t, db, plain.ID, "k2", "backup")
	addLegacyConfig(t, db, plain.ID, "m", `["Default","backup"]`)

	// 重复执行不应产生新的变化
	for i := 0; i < 2; i++ {
		if err := applyDataMigrations(db); err != nil {
			t.Fatal(err)
		}
	}

	var channels []models.Channel
	db.Preload("ChannelKeys").Preload("ModelConfigs.EndpointTypeRows").Order("id").Find(&channels)
	if len(channels) != 3 {
		t.Fatalf("want 3 channels, got %d", len(channels))
	}
	describe := func(ch models.Channel) (keys, configs []string) {
		for _, key := range ch.ChannelKeys {
			keys = append(keys, key.ChannelKeyValue)
		}
		for _, config := range ch.ModelConfigs {
			configs = append(configs, config.Model)
			if len(config.EndpointTypeRows) != 1 || config.Weight != 70 {
				t.Errorf("config %s lost endpoint rows or weight", config.Model)
			}
		}
		sort.Strings(configs)
		return
	}
	assert := func(ch models.Channel, name string, wantKeys, wantConfigs []string) {
		keys, configs := describe(ch)
		if ch.Name != name || !equal(keys, wantKeys) || !equal(configs, wantConfigs) {
			t.Errorf("%s: keys=%v configs=%v", ch.Name, keys, configs)
		}
	}
	assert(channels[0], "mixed", []string{"k-default"}, []string{"gpt", "orphan", "shared"})
	assert(channels[1], "plain", []string{"k1", "k2"}, []string{"m"})
	assert(channels[2], "mixed - claude", []string{"k-claude"}, []string{"claude", "shared"})
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFreshDatabaseMigrates(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "hydra.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := RunMigrations(db); err != nil {
			t.Fatal(err)
		}
	}
	if applied, err := migrationApplied(db, latestSchemaVersion); err != nil || !applied {
		t.Fatalf("latest version should be marked: %v %v", applied, err)
	}
}
