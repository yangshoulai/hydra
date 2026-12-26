package repository

import (
	"context"
	"testing"

	"github.com/yangshoulai/hydra/internal/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAccessTokenUpdateKeepsConcurrentCounters(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/t.db"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.AccessToken{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := NewAccessTokenRepository(db)
	budget := 5.0
	token := &models.AccessToken{Name: "a", Token: "tok", TokenHash: hashToken("tok"), Status: "active", BudgetUSD: &budget, RPMLimit: 9}
	if err := repo.Create(ctx, token); err != nil {
		t.Fatal(err)
	}
	stale, _ := repo.FindByID(ctx, token.ID)
	if _, err := repo.FindByToken(ctx, "tok"); err != nil { // 预热鉴权缓存
		t.Fatal(err)
	}
	if err := repo.IncrementTokenUsage(ctx, token.ID, 10, 20); err != nil {
		t.Fatal(err)
	}

	stale.Name, stale.Status, stale.BudgetUSD, stale.RPMLimit = "b", "disabled", nil, 0
	if err := repo.Update(ctx, stale); err != nil {
		t.Fatal(err)
	}
	got, err := repo.FindByToken(ctx, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "b" || got.Status != "disabled" || got.BudgetUSD != nil || got.RPMLimit != 0 {
		t.Fatalf("editable fields not updated: %+v", got)
	}
	if got.PromptTokens != 10 || got.CompletionTokens != 20 {
		t.Fatalf("usage counters were overwritten: %+v", got)
	}
	if exists, _ := repo.ExistsByName(ctx, "b", token.ID); exists {
		t.Fatal("a token must not conflict with itself")
	}
	if exists, _ := repo.ExistsByName(ctx, "b", 0); !exists {
		t.Fatal("duplicate name should be detected")
	}
}
