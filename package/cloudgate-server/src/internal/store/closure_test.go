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

func TestClosureRequestRequiresAdminApprovalAndNeverDeletesData(t *testing.T) {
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
	admin, err := accounts.Register(ctx, "13800138011", "admin-password-long", grants)
	if err != nil {
		t.Fatal(err)
	}
	user, err := accounts.Register(ctx, "13800138012", "user-password-long", grants)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO account_roles(account_id,role,granted_at) VALUES(?,?,?)", admin.ID, "admin", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	session, err := accounts.Login(ctx, user.Phone, "user-password-long")
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.RequestAccountClosure(ctx, user.ID); err != nil {
		t.Fatal(err)
	}
	if err := accounts.RequestAccountClosure(ctx, user.ID); !errors.Is(err, ErrClosurePending) {
		t.Fatalf("duplicate request error = %v", err)
	}
	active, err := accounts.AuthenticateSession(ctx, session.Token)
	if err != nil || active.ID != user.ID {
		t.Fatalf("pending request must not disable account: %+v %v", active, err)
	}
	requests, err := accounts.ListClosureRequests(ctx, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || requests[0].Status != "pending" {
		t.Fatalf("unexpected requests: %+v", requests)
	}
	requestID := requests[0].ID
	if err := accounts.ReviewAccountClosure(ctx, "not-an-admin", requestID, true); err == nil {
		t.Fatal("non-admin approval must fail")
	}
	if err := accounts.ReviewAccountClosure(ctx, admin.ID, requestID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.AuthenticateSession(ctx, session.Token); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("approved closure must revoke session: %v", err)
	}
	var status string
	if err := db.QueryRowContext(ctx, "SELECT status FROM accounts WHERE id=?", user.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "disabled" {
		t.Fatalf("approved closure status = %q", status)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM accounts WHERE id=?", user.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("account row must be retained")
	}
	var auditCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM security_audit WHERE subject_id=? AND action='account.closure_approved'", user.ID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatal("approval must be audited")
	}
}
