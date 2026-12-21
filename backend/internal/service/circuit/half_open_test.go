package circuit

import (
	"testing"
	"time"
)

func TestChannelKeyBreakerHalfOpenAllowsSingleProbe(t *testing.T) {
	breaker := &ChannelKeyBreaker{
		state:            KeyStateCooling,
		failureCount:     3,
		lastFailure:      time.Now().Add(-time.Minute),
		failureThreshold: 3,
		coolingDuration:  time.Millisecond,
	}

	if !breaker.IsAvailable() {
		t.Fatal("cooling breaker should become probe-eligible after cooling window")
	}
	ok, acquired := breaker.TryAcquireProbe()
	if !ok || !acquired {
		t.Fatalf("expected first probe to be acquired, ok=%v acquired=%v", ok, acquired)
	}
	if breaker.IsAvailable() {
		t.Fatal("half-open breaker must reject concurrent probes")
	}

	breaker.RecordSoftFailure()
	breaker.lastFailure = time.Now().Add(-10 * time.Minute)
	if !breaker.IsAvailable() {
		t.Fatal("after failed probe and elapsed cooling, breaker should be probe-eligible again")
	}

	ok, acquired = breaker.TryAcquireProbe()
	if !ok || !acquired {
		t.Fatalf("expected second probe to be acquired, ok=%v acquired=%v", ok, acquired)
	}
	breaker.RecordSuccess()
	if !breaker.IsAvailable() {
		t.Fatal("successful half-open probe should restore active state")
	}
}

func TestModelConfigBreakerReleaseUnusedProbe(t *testing.T) {
	breaker := &ChannelModelConfigBreaker{
		state:            ModelConfigStateCooling,
		failureCount:     3,
		lastFailure:      time.Now().Add(-time.Minute),
		failureThreshold: 3,
		coolingDuration:  time.Millisecond,
	}

	ok, acquired := breaker.TryAcquireProbe()
	if !ok || !acquired {
		t.Fatalf("expected probe to be acquired, ok=%v acquired=%v", ok, acquired)
	}
	if breaker.IsAvailable() {
		t.Fatal("half-open probe in flight should not be available")
	}
	breaker.ReleaseProbe()
	if !breaker.IsAvailable() {
		t.Fatal("released unused probe should make the cooled breaker probe-eligible again")
	}
}

func TestKeyBreakerBlockUntil(t *testing.T) {
	kb := &ChannelKeyBreaker{keyID: 1, state: KeyStateActive, failureThreshold: 3, coolingDuration: time.Minute}
	if !kb.IsAvailable() {
		t.Fatal("fresh key should be available")
	}
	if !kb.BlockUntil(time.Now().Add(time.Hour)) {
		t.Fatal("first block should apply")
	}
	if kb.BlockUntil(time.Now().Add(time.Minute)) {
		t.Fatal("shorter block must not shrink existing block")
	}
	if kb.IsAvailable() {
		t.Fatal("blocked key should be unavailable")
	}
	if ok, _ := kb.TryAcquireProbe(); ok {
		t.Fatal("blocked key should not be routable")
	}
	kb.RecordSuccess()
	if !kb.IsAvailable() {
		t.Fatal("success should clear block")
	}
	kb.BlockUntil(time.Now().Add(-time.Second))
	if !kb.IsAvailable() {
		t.Fatal("expired block should not affect availability")
	}
}
