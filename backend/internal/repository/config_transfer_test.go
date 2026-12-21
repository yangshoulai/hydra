package repository

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openTransferDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "t.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Channel{}, &models.ChannelKey{}, &models.ChannelModelConfig{},
		&models.ChannelModelConfigEndpointType{}, &models.Model{}, &models.AccessToken{}, &models.RequestUsageRecord{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestConfigBundleRoundTripAndClone(t *testing.T) {
	ctx := context.Background()
	src := openTransferDB(t)
	channel := &models.Channel{Name: "c1", BaseURL: "https://a.example", Status: "active", Weight: 50,
		BodyRules: []models.BodyRule{{Op: "delete", Path: "logprobs"}}}
	if err := src.Create(channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := src.Create(&models.ChannelKey{ChannelID: channel.ID, ChannelKeyValue: "sk-1", Status: "active", ChannelKeyGroup: "Default"}).Error; err != nil {
		t.Fatal(err)
	}
	cfgRepo := NewChannelModelConfigRepository(src)
	if err := cfgRepo.Create(ctx, &models.ChannelModelConfig{ChannelID: channel.ID, Model: "m", ChannelModel: "up-m", Weight: 10, Priority: 5,
		Status: "active", EndpointTypes: []string{endpoint.TypeAnthropicMessages}, KeyGroups: []string{"Default"},
		ProtocolMap: map[string]string{endpoint.TypeAnthropicMessages: endpoint.TypeOpenAIChatCompletions}}); err != nil {
		t.Fatal(err)
	}
	if err := src.Create(&models.AccessToken{Name: "t1", Token: "hydra-x", TokenHash: models.HashToken("hydra-x"), Status: "active", RPMLimit: 10}).Error; err != nil {
		t.Fatal(err)
	}

	transfer := NewConfigTransferRepository(src)
	withoutSecrets, err := transfer.Export(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(withoutSecrets.Channels[0].Keys) != 0 || withoutSecrets.Tokens[0].Token != "" {
		t.Fatal("secrets must not be exported by default")
	}
	bundle, err := transfer.Export(ctx, true)
	if err != nil {
		t.Fatal(err)
	}

	dst := openTransferDB(t)
	report, err := NewConfigTransferRepository(dst).Import(ctx, bundle, models.HashToken, models.MaskToken)
	if err != nil {
		t.Fatal(err)
	}
	if report.ChannelsCreated != 1 || report.KeysCreated != 1 || report.TokensCreated != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	var cfg models.ChannelModelConfig
	if err := dst.First(&cfg).Error; err != nil {
		t.Fatal(err)
	}
	if cfg.Priority != 5 || cfg.ProtocolMap[endpoint.TypeAnthropicMessages] != endpoint.TypeOpenAIChatCompletions {
		t.Fatalf("model config not preserved: %+v", cfg)
	}
	var rows int64
	dst.Model(&models.ChannelModelConfigEndpointType{}).Count(&rows)
	if rows != 1 {
		t.Fatalf("endpoint type rows must be created, got %d", rows)
	}

	again, err := NewConfigTransferRepository(dst).Import(ctx, bundle, models.HashToken, models.MaskToken)
	if err != nil || again.ChannelsCreated != 0 || len(again.ChannelsSkipped) != 1 || len(again.TokensSkipped) != 1 {
		t.Fatalf("re-import should skip existing: %+v %v", again, err)
	}

	clone, err := transfer.CloneChannel(ctx, channel.ID, "c1-copy")
	if err != nil {
		t.Fatal(err)
	}
	var keyCount, cfgCount int64
	src.Model(&models.ChannelKey{}).Where("channel_id = ?", clone.ID).Count(&keyCount)
	src.Model(&models.ChannelModelConfig{}).Where("channel_id = ?", clone.ID).Count(&cfgCount)
	if clone.Status != "inactive" || keyCount != 0 || cfgCount != 1 {
		t.Fatalf("clone wrong: status=%s keys=%d cfgs=%d", clone.Status, keyCount, cfgCount)
	}
}
