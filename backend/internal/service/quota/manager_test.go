package quota

import (
	"context"
	"testing"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
)

type fakeSpend struct{ spent float64 }

func (f fakeSpend) SpentSince(context.Context, uint, *time.Time) (float64, error) {
	return f.spent, nil
}

func TestRPMAndConcurrency(t *testing.T) {
	m := NewManager(nil, nil)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	token := &models.AccessToken{ID: 1, RPMLimit: 2, MaxConcurrency: 1}

	release, rej := m.Acquire(context.Background(), token)
	if rej != nil {
		t.Fatal(rej)
	}
	if _, rej := m.Acquire(context.Background(), token); rej == nil || rej.Code != "concurrency_limit_exceeded" {
		t.Fatalf("expected concurrency rejection, got %v", rej)
	}
	release()
	release() // 幂等
	r2, rej := m.Acquire(context.Background(), token)
	if rej != nil {
		t.Fatal(rej)
	}
	r2()
	if _, rej := m.Acquire(context.Background(), token); rej == nil || rej.Code != "rate_limit_exceeded" || rej.RetryAfter <= 0 {
		t.Fatalf("expected rpm rejection with retry-after, got %+v", rej)
	}
	now = now.Add(61 * time.Second)
	if r, rej := m.Acquire(context.Background(), token); rej != nil {
		t.Fatalf("window should slide: %v", rej)
	} else {
		r()
	}
}

func TestTPM(t *testing.T) {
	m := NewManager(nil, nil)
	token := &models.AccessToken{ID: 2, TPMLimit: 100}
	r, rej := m.Acquire(context.Background(), token)
	if rej != nil {
		t.Fatal(rej)
	}
	m.AddUsage(2, 150, nil)
	r()
	if _, rej := m.Acquire(context.Background(), token); rej == nil {
		t.Fatal("expected tpm rejection")
	}
}

func TestBudgetAndAlerts(t *testing.T) {
	var levels []int
	m := NewManager(fakeSpend{spent: 7}, func(_ uint, _ string, level int, _, _ float64, _ string) { levels = append(levels, level) })
	budget := 10.0
	token := &models.AccessToken{ID: 3, Name: "t", BudgetUSD: &budget, BudgetPeriod: models.BudgetPeriodMonthly}
	r, rej := m.Acquire(context.Background(), token)
	if rej != nil {
		t.Fatal(rej)
	}
	cost := 1.5
	m.AddUsage(3, 10, &cost) // 8.5 → 80%
	m.AddUsage(3, 10, &cost) // 10 → 100%
	m.AddUsage(3, 10, &cost) // 已告警，不重复
	r()
	if len(levels) != 2 || levels[0] != 80 || levels[1] != 100 {
		t.Fatalf("unexpected alert levels: %v", levels)
	}
	if _, rej := m.Acquire(context.Background(), token); rej == nil || rej.Code != "insufficient_quota" {
		t.Fatalf("expected budget rejection, got %v", rej)
	}
	if snap := m.Snapshot(3); snap.PeriodSpentUSD == nil || *snap.PeriodSpentUSD != 11.5 {
		t.Fatalf("snapshot spent wrong: %+v", snap)
	}
}

func TestUnlimitedTokenNotTracked(t *testing.T) {
	m := NewManager(nil, nil)
	r, rej := m.Acquire(context.Background(), &models.AccessToken{ID: 4})
	if rej != nil {
		t.Fatal(rej)
	}
	r()
	if len(m.tokens) != 0 {
		t.Fatal("unlimited tokens should not allocate state")
	}
}
