package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

func TestBootstrapRequiresAndSupportsPasswordChange(t *testing.T) {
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
	_, err = accounts.BootstrapSuperadmin(ctx, "13800138007", "initial-bootstrap-password")
	if err != nil {
		t.Fatal(err)
	}
	session, err := accounts.Login(ctx, "13800138007", "initial-bootstrap-password")
	if err != nil {
		t.Fatal(err)
	}
	if !session.ForcePasswordChange {
		t.Fatal("bootstrap session must require password change")
	}
	if err := accounts.ChangeOwnPassword(ctx, session.AccountID, session.Token, "replacement-bootstrap-password"); err != nil {
		t.Fatal(err)
	}
	updated, err := accounts.AuthenticateSession(ctx, session.Token)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ForcePasswordChange {
		t.Fatal("password change requirement should be cleared")
	}
	if _, err := accounts.Login(ctx, "13800138007", "replacement-bootstrap-password"); err != nil {
		t.Fatalf("replacement password login failed: %v", err)
	}
	if _, err := accounts.Login(ctx, "13800138007", "initial-bootstrap-password"); err == nil {
		t.Fatal("old password should no longer work")
	}
}
