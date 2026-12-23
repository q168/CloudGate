package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

func TestAdminPasswordResetRevokesSessionsAndAuditsWithoutSecret(t *testing.T) {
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
	grants := []ConsentGrant{{Kind: account.ConsentWiFi, Version: "1"}, {Kind: account.ConsentStorage, Version: "1"}, {Kind: account.ConsentPrivacy, Version: "1"}}
	admin, err := accounts.Register(ctx, "13800138001", "admin-initial-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	user, err := accounts.Register(ctx, "13800138002", "user-initial-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO account_roles(account_id,role,granted_at) VALUES(?,?,?)", admin.ID, "superadmin", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	session, err := accounts.Login(ctx, "13800138002", "user-initial-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.SetAccountPassword(ctx, admin.ID, user.ID, "new-user-password-123", true); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.AuthenticateSession(ctx, session.Token); err == nil {
		t.Fatal("expected existing user session to be revoked")
	}
	if _, err := accounts.Login(ctx, "13800138002", "user-initial-password"); err == nil {
		t.Fatal("old password must no longer work")
	}
	if _, err := accounts.Login(ctx, "13800138002", "new-user-password-123"); err != nil {
		t.Fatalf("new password should work: %v", err)
	}
	list, err := accounts.ListAccounts(ctx, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, item := range list {
		if item.ID == user.ID {
			found = true
			if !item.ForcePasswordChange {
				t.Fatal("force password change flag was not set")
			}
		}
	}
	if !found {
		t.Fatal("target account missing from admin listing")
	}
	audit, err := accounts.ListAudit(ctx, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) != 1 || audit[0].Action != "account.password_reset" {
		t.Fatalf("unexpected audit events: %+v", audit)
	}
	if string(audit[0].Details) == "" || strings.Contains(string(audit[0].Details), "password") {
		t.Fatal("audit must not contain password material")
	}
}

func TestGrantRoleRequiresSuperadmin(t *testing.T) {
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
	grants := []ConsentGrant{{Kind: account.ConsentWiFi, Version: "1"}, {Kind: account.ConsentStorage, Version: "1"}, {Kind: account.ConsentPrivacy, Version: "1"}}
	actor, err := accounts.Register(ctx, "13800138003", "ordinary-user-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	target, err := accounts.Register(ctx, "13800138004", "another-user-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.GrantRole(ctx, actor.ID, target.ID, "admin"); err == nil {
		t.Fatal("ordinary account must not grant roles")
	}
}

func TestSuperadminRoleGrantIsAudited(t *testing.T) {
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
	actor, err := accounts.Register(ctx, "13800138005", "superadmin-password-123", grants)
	if err != nil {
		t.Fatal(err)
	}
	target, err := accounts.Register(ctx, "13800138006", "target-account-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO account_roles(account_id,role,granted_at) VALUES(?,?,?)",
		actor.ID, "superadmin", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}

	if err := accounts.GrantRole(ctx, actor.ID, target.ID, "admin"); err != nil {
		t.Fatalf("superadmin should grant admin role: %v", err)
	}
	role, err := accounts.Role(ctx, target.ID)
	if err != nil || role != "admin" {
		t.Fatalf("role=%q err=%v", role, err)
	}
	events, err := accounts.ListAudit(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Action != "account.role_changed" {
		t.Fatalf("role grant should be audited, got %+v", events)
	}
	if err := accounts.GrantRole(ctx, actor.ID, target.ID, "owner"); err != ErrInvalidRole {
		t.Fatalf("invalid role error=%v, want ErrInvalidRole", err)
	}
}

func TestCannotDemoteLastActiveSuperadmin(t *testing.T) {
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
	first, err := accounts.Register(ctx, "13800138007", "first-superadmin-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	second, err := accounts.Register(ctx, "13800138008", "second-superadmin-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO account_roles(account_id,role,granted_at) VALUES(?,?,?)",
		first.ID, "superadmin", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}

	if err := accounts.GrantRole(ctx, first.ID, first.ID, "admin"); err != ErrLastSuperadmin {
		t.Fatalf("demoting the last superadmin: got %v, want ErrLastSuperadmin", err)
	}
	role, err := accounts.Role(ctx, first.ID)
	if err != nil || role != "superadmin" {
		t.Fatalf("first superadmin role changed unexpectedly: role=%q err=%v", role, err)
	}

	if err := accounts.GrantRole(ctx, first.ID, second.ID, "superadmin"); err != nil {
		t.Fatalf("grant second superadmin: %v", err)
	}
	if err := accounts.GrantRole(ctx, first.ID, first.ID, "admin"); err != nil {
		t.Fatalf("demotion should succeed when another active superadmin exists: %v", err)
	}
	role, err = accounts.Role(ctx, second.ID)
	if err != nil || role != "superadmin" {
		t.Fatalf("second superadmin role=%q err=%v", role, err)
	}
}

func TestListAccountsPaginationIncludesDisabledAndDeletedForReconciliation(t *testing.T) {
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
	first, err := accounts.Register(ctx, "13800138101", "first-account-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	second, err := accounts.Register(ctx, "13800138102", "second-account-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	third, err := accounts.Register(ctx, "13800138103", "third-account-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.DisableAccount(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := accounts.DeleteAccount(ctx, third.ID); err != nil {
		t.Fatal(err)
	}

	// Startup quota reconciliation must visit every account, including
	// disabled/deleted accounts whose files are deliberately retained.
	seen := make(map[string]string)
	for offset := 0; ; offset++ {
		page, err := accounts.ListAccounts(ctx, 1, offset)
		if err != nil {
			t.Fatalf("list page %d: %v", offset, err)
		}
		if len(page) == 0 {
			break
		}
		seen[page[0].ID] = page[0].Status
	}
	if len(seen) != 3 {
		t.Fatalf("pagination returned %d accounts, want all 3: %+v", len(seen), seen)
	}
	if seen[first.ID] != "active" || seen[second.ID] != "disabled" || seen[third.ID] != "deleted" {
		t.Fatalf("pagination omitted or changed account states: %+v", seen)
	}
}
