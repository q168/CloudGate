package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

func newAdminAPITest(t *testing.T) (http.Handler, string, string, string, func()) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(ctx, filepath.Join(root, "cloudgate.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, db, os.DirFS("../../migrations")); err != nil {
		t.Fatal(err)
	}
	accounts, err := store.NewAccountStore(db, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	grants := []store.ConsentGrant{
		{Kind: account.ConsentWiFi, Version: "1"},
		{Kind: account.ConsentStorage, Version: "1"},
		{Kind: account.ConsentPrivacy, Version: "1"},
	}
	super, err := accounts.Register(ctx, "13800138041", "superadmin-initial-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := accounts.Register(ctx, "13800138042", "ordinary-admin-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if _, err := db.ExecContext(ctx, "INSERT INTO account_roles(account_id,role,granted_at) VALUES(?,?,?)", super.ID, "superadmin", now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO account_roles(account_id,role,granted_at) VALUES(?,?,?)", admin.ID, "admin", now); err != nil {
		t.Fatal(err)
	}
	superSession, err := accounts.Login(ctx, "13800138041", "superadmin-initial-password")
	if err != nil {
		t.Fatal(err)
	}
	adminSession, err := accounts.Login(ctx, "13800138042", "ordinary-admin-password")
	if err != nil {
		t.Fatal(err)
	}
	return (AdminAPI{Accounts: accounts}).Handler(), superSession.Token, adminSession.Token, super.ID, func() { _ = db.Close() }
}

func callAdminAPI(handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAdminAPIRoleAuthorizationAndLastSuperadminConflict(t *testing.T) {
	handler, superToken, adminToken, superID, cleanup := newAdminAPITest(t)
	defer cleanup()

	if got := callAdminAPI(handler, http.MethodPut, "/admin/accounts/"+superID+"/role", "", `{"role":"admin"}`).Code; got != http.StatusUnauthorized {
		t.Fatalf("unauthenticated role change status=%d, want 401", got)
	}
	if got := callAdminAPI(handler, http.MethodPut, "/admin/accounts/"+superID+"/role", adminToken, `{"role":"admin"}`).Code; got != http.StatusForbidden {
		t.Fatalf("ordinary admin role change status=%d, want 403", got)
	}
	rec := callAdminAPI(handler, http.MethodPut, "/admin/accounts/"+superID+"/role", superToken, `{"role":"admin"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("last superadmin demotion status=%d body=%s, want 409", rec.Code, rec.Body.String())
	}
}

func TestAdminMeReturnsAuthenticatedRole(t *testing.T) {
	handler, superToken, adminToken, superID, cleanup := newAdminAPITest(t)
	defer cleanup()

	if got := callAdminAPI(handler, http.MethodGet, "/admin/me", "", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("unauthenticated identity status=%d, want 401", got)
	}
	rec := callAdminAPI(handler, http.MethodGet, "/admin/me", superToken, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), superID) || !strings.Contains(rec.Body.String(), "superadmin") {
		t.Fatalf("superadmin identity response status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = callAdminAPI(handler, http.MethodGet, "/admin/me", adminToken, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "admin") {
		t.Fatalf("admin identity response status=%d body=%s", rec.Code, rec.Body.String())
	}
}
