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

	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

func newRegistrationHandler(t *testing.T) http.Handler {
	t.Helper()
	ctx := context.Background()
	db, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "cloudgate.db"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func(){ _ = db.Close() })
	if err := store.Migrate(ctx, db, os.DirFS("../../migrations")); err != nil { t.Fatal(err) }
	accounts, err := store.NewAccountStore(db, 24*time.Hour)
	if err != nil { t.Fatal(err) }
	return (AuthAPI{Accounts: accounts}).Handler()
}

func TestRegisterRequiresAllIndependentConsents(t *testing.T) {
	handler := newRegistrationHandler(t)
	body := `{"phone":"13800138021","password":"correct-horse-battery","consents":{"wifi_terms":true,"storage_terms":true,"privacy_notice":true}}`
	req := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated { t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String()) }
	if !strings.Contains(rec.Body.String(), `"status":"active"`) { t.Fatalf("unexpected response: %s", rec.Body.String()) }
}

func TestRegisterRejectsMissingConsent(t *testing.T) {
	handler := newRegistrationHandler(t)
	body := `{"phone":"13800138022","password":"correct-horse-battery","consents":{"wifi_terms":true,"storage_terms":true,"privacy_notice":false}}`
	req := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest { t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String()) }
}
