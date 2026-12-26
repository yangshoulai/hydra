package availability

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fakeBreakers struct {
	openConfigs map[uint]bool
	openKeys    map[uint]bool
}

func (f fakeBreakers) IsModelConfigAvailable(id uint) bool { return !f.openConfigs[id] }
func (f fakeBreakers) IsKeyAvailable(id uint) bool         { return !f.openKeys[id] }

type world struct {
	t       *testing.T
	ctx     context.Context
	db      *gorm.DB
	repo    *repository.ModelRepository
	configs *repository.ChannelModelConfigRepository
}

func newWorld(t *testing.T) *world {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.Model{}, &models.Channel{}, &models.ChannelKey{}, &models.ChannelModelConfig{}, &models.ChannelModelConfigEndpointType{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return &world{t: t, ctx: context.Background(), db: db, repo: repository.NewModelRepository(db), configs: repository.NewChannelModelConfigRepository(db)}
}

func (w *world) model(name string) {
	if err := w.db.Create(&models.Model{Name: name, Source: models.ModelSourceManual}).Error; err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) channel(name, status string) uint {
	ch := models.Channel{Name: name, BaseURL: "https://example.com", Status: status, Weight: 100}
	if err := w.db.Create(&ch).Error; err != nil {
		w.t.Fatal(err)
	}
	return ch.ID
}

func (w *world) key(channelID uint, name, status string) uint {
	key := models.ChannelKey{ChannelID: channelID, ChannelKeyValue: fmt.Sprintf("sk-%d-%s-%s", channelID, name, status), Status: status}
	if err := w.db.Create(&key).Error; err != nil {
		w.t.Fatal(err)
	}
	return key.ID
}

func (w *world) config(channelID uint, model, status string, endpoints []string) uint {
	cfg := &models.ChannelModelConfig{ChannelID: channelID, Model: model, ChannelModel: model + "-up", Weight: 100, Status: status, EndpointTypes: endpoints}
	if err := w.configs.Create(w.ctx, cfg); err != nil {
		w.t.Fatal(err)
	}
	if len(endpoints) == 0 {
		// 模拟历史数据：没有结构化端点行的配置不可路由
		w.db.Where("channel_model_config_id = ?", cfg.ID).Delete(&models.ChannelModelConfigEndpointType{})
	}
	return cfg.ID
}

func names(t *testing.T, svc *Service, endpointType string) []string {
	t.Helper()
	list, err := svc.AvailableModels(context.Background(), endpointType)
	if err != nil {
		t.Fatalf("AvailableModels: %v", err)
	}
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, m.Name)
	}
	sort.Strings(out)
	return out
}

func TestAvailableModelsFollowsRoutingRules(t *testing.T) {
	w := newWorld(t)
	chat := []string{endpoint.TypeOpenAIChatCompletions}
	for _, name := range []string{"ok", "no-channel", "inactive-channel", "inactive-config", "no-key", "inactive-key", "no-endpoint", "messages-only", "unmanaged-only"} {
		if name != "unmanaged-only" {
			w.model(name)
		}
	}
	active := w.channel("active", "active")
	inactive := w.channel("inactive", "inactive")
	keyless := w.channel("keyless", "active")
	disabledKeys := w.channel("disabled-keys", "active")
	w.key(active, "Default", "active")
	w.key(inactive, "Default", "active")
	w.key(disabledKeys, "Default", "inactive")

	w.config(active, "ok", "active", chat)
	w.config(inactive, "inactive-channel", "active", chat)
	w.config(active, "inactive-config", "inactive", chat)
	w.config(keyless, "no-key", "active", chat)
	w.config(disabledKeys, "inactive-key", "active", chat)
	w.config(active, "no-endpoint", "active", nil)
	w.config(active, "messages-only", "active", []string{endpoint.TypeAnthropicMessages})
	w.config(active, "unmanaged-only", "active", chat)

	svc := NewService(w.repo, nil)
	if got, want := names(t, svc, ""), []string{"messages-only", "ok"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("any endpoint: got %v want %v", got, want)
	}
	if got, want := names(t, svc, endpoint.TypeOpenAIChatCompletions), []string{"ok"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("chat endpoint: got %v want %v", got, want)
	}
}

func TestAvailableModelsSkipsOpenBreakers(t *testing.T) {
	w := newWorld(t)
	chat := []string{endpoint.TypeOpenAIChatCompletions}
	w.model("a")
	w.model("b")
	ch := w.channel("c", "active")
	k1 := w.key(ch, "Default", "active")
	k2 := w.key(ch, "Backup", "active")
	cfgA := w.config(ch, "a", "active", chat)
	w.config(ch, "b", "active", chat)

	// 渠道密钥服务该渠道的全部模型：只要还有一个可用密钥，两个模型都可用；全部熔断则都不可用
	svc := NewService(w.repo, fakeBreakers{openKeys: map[uint]bool{k1: true}})
	if got, want := names(t, svc, ""), []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("one key open: got %v want %v", got, want)
	}
	svc = NewService(w.repo, fakeBreakers{openKeys: map[uint]bool{k1: true, k2: true}})
	if got := names(t, svc, ""); len(got) != 0 {
		t.Fatalf("all keys open: got %v want none", got)
	}

	svc = NewService(w.repo, fakeBreakers{openConfigs: map[uint]bool{cfgA: true}, openKeys: map[uint]bool{k2: true}})
	if got, want := names(t, svc, ""), []string{"b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("config breaker: got %v want %v", got, want)
	}
}
