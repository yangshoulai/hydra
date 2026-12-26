package admin

import (
	"testing"
	"time"
)

func TestParseExpiresAt(t *testing.T) {
	if got, err := parseExpiresAt(" "); got != nil || err != nil {
		t.Fatalf("empty value means never expires, got %v %v", got, err)
	}
	future := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	for _, value := range []string{
		future.UTC().Format(time.RFC3339),
		future.In(time.FixedZone("client", 8*3600)).Format(time.RFC3339),
		future.Local().Format("2006-01-02 15:04:05"),
	} {
		got, err := parseExpiresAt(value)
		if err != nil || !got.Equal(future) {
			t.Fatalf("%s: got %v %v, want %v", value, got, err, future)
		}
	}
	for _, value := range []string{"tomorrow", time.Now().Add(-time.Hour).Format(time.RFC3339)} {
		if _, err := parseExpiresAt(value); err == nil {
			t.Fatalf("%s should be rejected", value)
		}
	}
}
