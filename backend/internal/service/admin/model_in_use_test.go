package admin

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 停用的渠道模型仍会阻止删除，因此列表的渠道数必须把它算进来，报错也要指明渠道。
func TestDisabledChannelModelIsCountedAndNamedOnDelete(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/t.db"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Channel{}, &models.ChannelKey{}, &models.Model{}, &models.ChannelModelConfig{}, &models.ChannelModelConfigEndpointType{}, &models.AccessToken{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	configRepo := repository.NewChannelModelConfigRepository(db)
	service := NewModelService(repository.NewModelRepository(db), configRepo, repository.NewModelCatalogRepository(db), repository.NewAccessTokenRepository(db), slog.New(slog.NewTextHandler(io.Discard, nil)))

	model := &models.Model{Name: "grok-4.5"}
	on := &models.Channel{Name: "启用渠道", BaseURL: "http://a", Status: "active"}
	off := &models.Channel{Name: "停用渠道", BaseURL: "http://b", Status: "disabled"}
	for _, row := range []any{model, on, off} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	first := &models.ChannelModelConfig{ChannelID: on.ID, Model: model.Name, ChannelModel: "grok-4.5", Weight: 1, Status: "inactive"}
	second := &models.ChannelModelConfig{ChannelID: off.ID, Model: model.Name, ChannelModel: "grok-4.5", Weight: 1, Status: "active"}
	for _, config := range []*models.ChannelModelConfig{first, second} {
		if err := configRepo.Create(ctx, config); err != nil {
			t.Fatal(err)
		}
	}

	list, err := service.ListWithFilter(ctx, ModelListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got := list.Items[0]; got.ChannelCount != 2 || got.ActiveChannelCount != 0 {
		t.Fatalf("counts = %d active %d, want 2 active 0", got.ChannelCount, got.ActiveChannelCount)
	}

	err = service.Delete(ctx, model.ID)
	var inUse *ModelInUseError
	if !errors.Is(err, ErrModelInUse) || !errors.As(err, &inUse) || !reflect.DeepEqual(inUse.Channels, []string{"启用渠道", "停用渠道"}) {
		t.Fatalf("delete error = %v", err)
	}

	for _, config := range []*models.ChannelModelConfig{first, second} {
		if err := configRepo.Delete(ctx, config.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Delete(ctx, model.ID); err != nil {
		t.Fatalf("delete after unlinking: %v", err)
	}
}
