package admin

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/yangshoulai/hydra/internal/models"
	"github.com/yangshoulai/hydra/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestLoginGuardLimitsFailuresPerSource(t *testing.T) {
	guard := NewLoginGuard()
	now := time.Now()
	guard.now = func() time.Time { return now }
	for range loginFailureLimit {
		if guard.RetryAfter("a") != 0 {
			t.Fatal("blocked too early")
		}
		guard.Fail("a")
	}
	if guard.RetryAfter("a") != loginFailureWindow || guard.RetryAfter("b") != 0 {
		t.Fatal("only the failing source should be blocked")
	}
	now = now.Add(loginFailureWindow)
	if guard.RetryAfter("a") != 0 {
		t.Fatal("block should expire")
	}
	guard.Fail("a")
	guard.Reset("a")
	if len(guard.failures) != 0 {
		t.Fatal("success should clear failures")
	}
}

func TestChangePasswordRevokesOtherSessions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/t.db"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.AdminUser{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := repository.NewAdminUserRepository(db)
	user := &models.AdminUser{Username: "hydra"}
	if err := user.SetPassword(models.DefaultAdminPassword); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	jwtService, err := NewJWTService(strings.Repeat("s", 40))
	if err != nil {
		t.Fatal(err)
	}
	service := NewAuthService(slog.New(slog.NewTextHandler(io.Discard, nil)), repo, jwtService)

	session, err := service.Login(ctx, &LoginRequest{Username: "hydra", Password: models.DefaultAdminPassword})
	if err != nil || !session.User.DefaultPassword {
		t.Fatalf("default password should be reported: %+v %v", session, err)
	}
	time.Sleep(1100 * time.Millisecond) // JWT 签发时间精确到秒
	if _, err := service.ChangePassword(ctx, user.ID, &ChangePasswordRequest{OldPassword: models.DefaultAdminPassword, NewPassword: models.DefaultAdminPassword}); err == nil {
		t.Fatal("new password must differ")
	}
	renewed, err := service.ChangePassword(ctx, user.ID, &ChangePasswordRequest{OldPassword: models.DefaultAdminPassword, NewPassword: "a-better-one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RefreshToken(ctx, &RefreshTokenRequest{RefreshToken: session.RefreshToken}); err == nil {
		t.Fatal("sessions created before the change should be revoked")
	}
	if _, err := service.RefreshToken(ctx, &RefreshTokenRequest{RefreshToken: renewed.RefreshToken}); err != nil {
		t.Fatalf("the current session should stay signed in: %v", err)
	}
	if again, err := service.Login(ctx, &LoginRequest{Username: "hydra", Password: "a-better-one"}); err != nil || again.User.DefaultPassword {
		t.Fatalf("login with the new password: %+v %v", again, err)
	}
}
