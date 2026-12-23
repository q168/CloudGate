package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

func TestAccountRegistrationLoginAndSessionRevocation(t *testing.T) {
	ctx := context.Background()
	dir := privateTestDir(t)
	db, err := OpenSQLite(ctx, filepath.Join(dir, "cloudgate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	migrations := os.DirFS("../../migrations")
	if err := Migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	accounts, err := NewAccountStore(db, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	grants := []ConsentGrant{
		{Kind: account.ConsentWiFi, Version: "wifi-terms-v1"},
		{Kind: account.ConsentStorage, Version: "storage-terms-v1"},
		{Kind: account.ConsentPrivacy, Version: "privacy-v1"},
	}
	created, err := accounts.Register(ctx, "13800138000", "a-long-and-unique-password", grants)
	if err != nil {
		t.Fatalf("register account: %v", err)
	}
	if created.ID == "" || created.Status != "active" || created.QuotaBytes != 0 {
		t.Fatalf("unexpected new account: %+v", created)
	}
	active, err := accounts.HasActiveConsent(ctx, created.ID, account.ConsentStorage)
	if err != nil || !active {
		t.Fatalf("storage consent should be active: active=%v err=%v", active, err)
	}
	if err := accounts.RevokeConsent(ctx, created.ID, account.ConsentStorage); err != nil {
		t.Fatalf("revoke storage consent: %v", err)
	}
	active, err = accounts.HasActiveConsent(ctx, created.ID, account.ConsentStorage)
	if err != nil || active {
		t.Fatalf("storage consent should be revoked: active=%v err=%v", active, err)
	}
	wifiActive, err := accounts.HasActiveConsent(ctx, created.ID, account.ConsentWiFi)
	if err != nil || !wifiActive {
		t.Fatalf("revoking storage consent must not revoke Wi-Fi consent: active=%v err=%v", wifiActive, err)
	}
	if err := accounts.GrantConsent(ctx, created.ID, account.ConsentStorage, "storage-terms-v2"); err != nil {
		t.Fatalf("grant updated storage consent: %v", err)
	}
	active, err = accounts.HasActiveConsent(ctx, created.ID, account.ConsentStorage)
	if err != nil || !active {
		t.Fatalf("new storage consent should be active: active=%v err=%v", active, err)
	}
	if _, err := accounts.Login(ctx, "13800138000", "wrong-password-should-not-work"); !errors.Is(err, ErrAuthenticationFailed) {
		t.Fatalf("wrong password error = %v", err)
	}
	session, err := accounts.Login(ctx, "13800138000", "a-long-and-unique-password")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	authenticated, err := accounts.AuthenticateSession(ctx, session.Token)
	if err != nil {
		t.Fatalf("authenticate session: %v", err)
	}
	if authenticated.ID != created.ID {
		t.Fatalf("session account = %q, want %q", authenticated.ID, created.ID)
	}
	if err := accounts.DisableAccount(ctx, created.ID); err != nil {
		t.Fatalf("disable account: %v", err)
	}
	if _, err := accounts.AuthenticateSession(ctx, session.Token); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("disabled account session error = %v, want ErrInvalidSession", err)
	}
}
