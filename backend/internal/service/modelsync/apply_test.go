package modelsync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"testing"

	"github.com/yangshoulai/hydra/internal/endpoint"
	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type recordingRemover struct{ removed []uint }

func (r *recordingRemover) RemoveModelConfigBreaker(id uint) { r.removed = append(r.removed, id) }

type applyFixture struct {
	db       *gorm.DB
	svc      *SyncService
	remover  *recordingRemover
	channelA uint
	channelB uint
	configs  map[string]uint // channel_model -> id（渠道 A）
	otherID  uint            // 渠道 B 的配置
}

func newApplyFixture(t *testing.T) *applyFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.Channel{}, &models.ChannelKey{}, &models.ChannelModelConfig{}, &models.ChannelModelConfigEndpointType{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ctx := context.Background()
	channelRepo := repository.NewChannelRepository(db)
	configRepo := repository.NewChannelModelConfigRepository(db)
	f := &applyFixture{db: db, remover: &recordingRemover{}, configs: map[string]uint{}}
	for _, name := range []string{"A", "B"} {
		ch := &models.Channel{Name: name, BaseURL: "https://example.com", Status: "active", Weight: 50}
		if err := channelRepo.Create(ctx, ch); err != nil {
			t.Fatal(err)
		}
		if name == "A" {
			f.channelA = ch.ID
		} else {
			f.channelB = ch.ID
		}
	}
	create := func(channelID uint, model string) uint {
		cfg := &models.ChannelModelConfig{ChannelID: channelID, Model: model, ChannelModel: model, Weight: 100, Status: "active",
			EndpointTypes: models.EndpointTypes{endpoint.TypeOpenAIChatCompletions}, KeyGroups: models.KeyGroups{"Default"}}
		if err := configRepo.Create(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		return cfg.ID
	}
	for _, name := range []string{"m1", "m2", "m3"} {
		f.configs[name] = create(f.channelA, name)
	}
	f.otherID = create(f.channelB, "other")

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	f.svc = NewSyncService(logger, channelRepo, configRepo, repository.NewChannelKeyRepository(db), nil, nil)
	f.svc.SetBreakerRemover(f.remover)
	return f
}

// state 返回渠道 A 当前的 channel_model -> model 映射
func (f *applyFixture) state(t *testing.T) map[string]string {
	t.Helper()
	var rows []models.ChannelModelConfig
	if err := f.db.Where("channel_id = ?", f.channelA).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.ChannelModel] = row.Model
	}
	return out
}

func TestApplyDeleteThenReAddSameName(t *testing.T) {
	f := newApplyFixture(t)
	result, err := f.svc.ApplyChanges(context.Background(), f.channelA, ApplyRequest{
		DeleteModelIDs: []uint{f.configs["m1"]},
		UpdateModels:   []UpdateItem{{ID: f.configs["m2"], Model: "unified-m2", ChannelModel: "m2-new"}},
		AddModels:      []AddItem{{ChannelModel: "m1"}, {ChannelModel: "m4", Model: "unified-m4", EndpointTypes: []string{endpoint.TypeAnthropicMessages}}},
	})
	if err != nil {
		t.Fatalf("ApplyChanges: %v", err)
	}
	if result.AddedCount != 2 || result.UpdatedCount != 1 || result.DeletedCount != 1 {
		t.Fatalf("unexpected counts %+v", result)
	}
	want := map[string]string{"m1": "m1", "m2-new": "unified-m2", "m3": "m3", "m4": "unified-m4"}
	if got := f.state(t); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("state = %v, want %v", got, want)
	}
	// 新增未填权重时继承渠道权重
	var m1 models.ChannelModelConfig
	f.db.Where("channel_id = ? AND channel_model = ?", f.channelA, "m1").First(&m1)
	if m1.Weight != 50 {
		t.Fatalf("expected inherited weight 50, got %d", m1.Weight)
	}
	// 结构化端点行与配置一致
	var endpointRows int64
	f.db.Model(&models.ChannelModelConfigEndpointType{}).Where("endpoint_type = ?", endpoint.TypeAnthropicMessages).Count(&endpointRows)
	if endpointRows != 1 {
		t.Fatalf("expected endpoint row for m4, got %d", endpointRows)
	}
	removed := append([]uint{}, f.remover.removed...)
	sort.Slice(removed, func(i, j int) bool { return removed[i] < removed[j] })
	if fmt.Sprint(removed) != fmt.Sprint([]uint{f.configs["m1"], f.configs["m2"]}) {
		t.Fatalf("breakers removed for %v, want deleted m1 and renamed m2", removed)
	}
}

func TestApplyRejectsInvalidBatchWithoutWriting(t *testing.T) {
	cases := map[string]func(f *applyFixture) ApplyRequest{
		"delete config of another channel": func(f *applyFixture) ApplyRequest {
			return ApplyRequest{AddModels: []AddItem{{ChannelModel: "new"}}, DeleteModelIDs: []uint{f.otherID}}
		},
		"update missing config": func(f *applyFixture) ApplyRequest {
			return ApplyRequest{AddModels: []AddItem{{ChannelModel: "new"}}, UpdateModels: []UpdateItem{{ID: 9999, ChannelModel: "x"}}}
		},
		"duplicate add": func(f *applyFixture) ApplyRequest {
			return ApplyRequest{AddModels: []AddItem{{ChannelModel: "new"}, {ChannelModel: "new"}}}
		},
		"add collides with kept config": func(f *applyFixture) ApplyRequest {
			return ApplyRequest{AddModels: []AddItem{{ChannelModel: "m3"}}, DeleteModelIDs: []uint{f.configs["m1"]}}
		},
		"update and delete same id": func(f *applyFixture) ApplyRequest {
			return ApplyRequest{DeleteModelIDs: []uint{f.configs["m1"]}, UpdateModels: []UpdateItem{{ID: f.configs["m1"], ChannelModel: "m1"}}}
		},
		"unsupported endpoint": func(f *applyFixture) ApplyRequest {
			return ApplyRequest{AddModels: []AddItem{{ChannelModel: "new", EndpointTypes: []string{"Gemini"}}}, DeleteModelIDs: []uint{f.configs["m1"]}}
		},
		"weight out of range": func(f *applyFixture) ApplyRequest {
			return ApplyRequest{AddModels: []AddItem{{ChannelModel: "new", Weight: 5000}}}
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			f := newApplyFixture(t)
			before := f.state(t)
			_, err := f.svc.ApplyChanges(context.Background(), f.channelA, build(f))
			var applyErr *ApplyError
			if !errors.As(err, &applyErr) {
				t.Fatalf("expected ApplyError, got %v", err)
			}
			if after := f.state(t); fmt.Sprint(after) != fmt.Sprint(before) {
				t.Fatalf("state changed: %v -> %v", before, after)
			}
			var other int64
			f.db.Model(&models.ChannelModelConfig{}).Where("id = ?", f.otherID).Count(&other)
			if other != 1 || len(f.remover.removed) != 0 {
				t.Fatalf("other channel touched or breakers removed: other=%d removed=%v", other, f.remover.removed)
			}
		})
	}
}

func TestApplyRollsBackOnWriteFailure(t *testing.T) {
	f := newApplyFixture(t)
	// 模拟写入中途失败：插入名为 boom 的配置时数据库报错
	if err := f.db.Exec(`CREATE TRIGGER fail_boom BEFORE INSERT ON channel_model_configs
		WHEN NEW.channel_model = 'boom' BEGIN SELECT RAISE(ABORT, 'boom'); END`).Error; err != nil {
		t.Fatal(err)
	}
	before := f.state(t)
	_, err := f.svc.ApplyChanges(context.Background(), f.channelA, ApplyRequest{
		DeleteModelIDs: []uint{f.configs["m1"]},
		UpdateModels:   []UpdateItem{{ID: f.configs["m2"], Model: "changed", ChannelModel: "m2"}},
		AddModels:      []AddItem{{ChannelModel: "ok"}, {ChannelModel: "boom"}},
	})
	if err == nil {
		t.Fatal("expected write failure")
	}
	var applyErr *ApplyError
	if errors.As(err, &applyErr) {
		t.Fatalf("write failure should not be reported as validation error: %v", err)
	}
	if after := f.state(t); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("partial write not rolled back: %v -> %v", before, after)
	}
	var endpointRows int64
	f.db.Model(&models.ChannelModelConfigEndpointType{}).Count(&endpointRows)
	if endpointRows != 4 {
		t.Fatalf("endpoint rows changed after rollback: %d", endpointRows)
	}
	if len(f.remover.removed) != 0 {
		t.Fatalf("breakers must not be removed when the transaction fails: %v", f.remover.removed)
	}
}

func TestApplyUnknownChannel(t *testing.T) {
	f := newApplyFixture(t)
	if _, err := f.svc.ApplyChanges(context.Background(), 9999, ApplyRequest{}); !errors.Is(err, ErrChannelNotFound) {
		t.Fatalf("expected ErrChannelNotFound, got %v", err)
	}
}
