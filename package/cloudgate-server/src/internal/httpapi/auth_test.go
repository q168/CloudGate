package httpapi

import (
	"context"
	"fmt"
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
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(ctx, filepath.Join(root, "cloudgate.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(ctx, db, os.DirFS("../../migrations")); err != nil {
		t.Fatal(err)
	}
	accounts, err := store.NewAccountStore(db, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return (AuthAPI{Accounts: accounts}).Handler()
}

func TestRegisterRequiresAllIndependentConsents(t *testing.T) {
	handler := newRegistrationHandler(t)
	body := `{"phone":"13800138021","password":"correct-horse-battery","consents":{"wifi_terms":true,"storage_terms":true,"privacy_notice":true}}`
	req := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"active"`) {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}
}

func TestRegisterRejectsMissingConsent(t *testing.T) {
	handler := newRegistrationHandler(t)
	body := `{"phone":"13800138022","password":"correct-horse-battery","consents":{"wifi_terms":true,"storage_terms":true,"privacy_notice":false}}`
	req := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestLoginRateLimitByPhone(t *testing.T) {
	handler := newRegistrationHandler(t)
	register := `{"phone":"13800138031","password":"correct-horse-battery","consents":{"wifi_terms":true,"storage_terms":true,"privacy_notice":true}}`
	req := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(register))
	req.RemoteAddr = "192.0.2.30:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("registration status=%d", rec.Code)
	}

	for i := 0; i < 8; i++ {
		body := `{"phone":"13800138031","password":"incorrect-password"}`
		req = httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body))
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", 40+i)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status=%d", i+1, rec.Code)
		}
	}
	body := `{"phone":"13800138031","password":"incorrect-password"}`
	req = httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body))
	req.RemoteAddr = "192.0.2.99:1234"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("ninth attempt status=%d, want 429", rec.Code)
	}
}
func TestKDFSemaphoreRejectsExcessWork(t *testing.T) {
	api := AuthAPI{KDFSlots: make(chan struct{}, 1)}
	api.KDFSlots <- struct{}{}
	rec := httptest.NewRecorder()
	if api.acquireKDF(rec) {
		t.Fatal("expected full KDF semaphore to reject request")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if rec.Header().Get("Retry-After") != "1" {
		t.Fatal("expected short Retry-After hint")
	}
}
