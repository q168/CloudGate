package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

func TestSuperadminCanRevokeAdminRoleAndAuditChange(t *testing.T) {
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
	grants := []ConsentGrant{
		{Kind: account.ConsentWiFi, Version: "1"},
		{Kind: account.ConsentStorage, Version: "1"},
		{Kind: account.ConsentPrivacy, Version: "1"},
	}
	actor, err := accounts.Register(ctx, "13800138021", "superadmin-password-123", grants)
	if err != nil {
		t.Fatal(err)
	}
	target, err := accounts.Register(ctx, "13800138022", "target-user-password-123", grants)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if _, err := db.ExecContext(ctx, "INSERT INTO account_roles(account_id,role,granted_at) VALUES(?,?,?)", actor.ID, "superadmin", now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO account_roles(account_id,role,granted_at) VALUES(?,?,?)", target.ID, "admin", now); err != nil {
		t.Fatal(err)
	}

	if err := accounts.GrantRole(ctx, actor.ID, target.ID, "user"); err != nil {
		t.Fatalf("revoke admin role: %v", err)
	}
	role, err := accounts.Role(ctx, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if role != "" {
		t.Fatalf("revoked account role=%q, want ordinary user", role)
	}
	events, err := accounts.ListAudit(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Action != "account.role_changed" || string(events[0].Details) != `{"role":"user"}` {
		t.Fatalf("role revocation audit mismatch: %+v", events)
	}
}
