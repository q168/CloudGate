package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

func TestSuperadminCanRevealEncryptedUserPasswordAndAuditIt(t *testing.T) {
	ctx := context.Background()
	db, err := OpenSQLite(ctx, filepath.Join(privateTestDir(t), "cloudgate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db, os.DirFS("../../migrations")); err != nil {
		t.Fatal(err)
	}
	accounts, err := NewAccountStore(db, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	vault, err := account.NewPasswordVault(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	accounts.SetPasswordVault(vault)
	admin, err := accounts.BootstrapSuperadmin(ctx, "13800138005", "bootstrap-admin-password")
	if err != nil {
		t.Fatal(err)
	}
	grants := []ConsentGrant{{Kind: account.ConsentWiFi, Version: "1"}, {Kind: account.ConsentStorage, Version: "1"}, {Kind: account.ConsentPrivacy, Version: "1"}}
	user, err := accounts.Register(ctx, "13800138006", "user-password-to-view", grants)
	if err != nil {
		t.Fatal(err)
	}
	revealed, err := accounts.RevealAccountPassword(ctx, admin.ID, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if revealed != "user-password-to-view" {
		t.Fatalf("revealed password mismatch: %q", revealed)
	}
	audit, err := accounts.ListAudit(ctx, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	var viewed bool
	for _, event := range audit {
		if event.Action == "account.password_viewed" {
			viewed = true
		}
	}
	if len(audit) != 2 || !viewed {
		t.Fatalf("password reveal was not audited: %+v", audit)
	}
	if _, err := accounts.RevealAccountPassword(ctx, user.ID, user.ID); err == nil {
		t.Fatal("ordinary user must not reveal passwords")
	}
}
