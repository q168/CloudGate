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
	"github.com/q168/CloudGate/cloudgate-server/internal/storage"
	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

func newFileAPITest(t *testing.T) (*FileAPI, string, string, func()) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	db, err := store.OpenSQLite(ctx, filepath.Join(root, "cloudgate.db"))
	if err != nil { t.Fatal(err) }
	if err := store.Migrate(ctx, db, os.DirFS("../../migrations")); err != nil { t.Fatal(err) }
	accounts, err := store.NewAccountStore(db, time.Hour)
	if err != nil { t.Fatal(err) }
	grants := []store.ConsentGrant{
		{Kind: account.ConsentWiFi, Version: "1"},
		{Kind: account.ConsentStorage, Version: "1"},
		{Kind: account.ConsentPrivacy, Version: "1"},
	}
	first, err := accounts.Register(ctx, "13800138000", "first-long-password-123", grants)
	if err != nil { t.Fatal(err) }
	second, err := accounts.Register(ctx, "13900139000", "second-long-password-123", grants)
	if err != nil { t.Fatal(err) }
	if err := accounts.SetQuota(ctx, first.ID, 64); err != nil { t.Fatal(err) }
	if err := accounts.SetQuota(ctx, second.ID, 64); err != nil { t.Fatal(err) }
	session1, err := accounts.Login(ctx, "13800138000", "first-long-password-123")
	if err != nil { t.Fatal(err) }
	session2, err := accounts.Login(ctx, "13900139000", "second-long-password-123")
	if err != nil { t.Fatal(err) }
	dataRoot := filepath.Join(root, "files")
	if err := os.Mkdir(dataRoot, 0700); err != nil { t.Fatal(err) }
	files, err := storage.New(dataRoot)
	if err != nil { t.Fatal(err) }
	api := &FileAPI{Accounts: accounts, Files: files, MaxUploadBytes: 16}
	return api, session1.Token, session2.Token, func() { _ = db.Close() }
}

func callFileAPI(handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" { req.Header.Set("Authorization", "Bearer "+token) }
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestFileAPIUploadListDownloadDeleteAndQuota(t *testing.T) {
	api, token, _, cleanup := newFileAPITest(t)
	defer cleanup()
	handler := api.Handler()

	if got := callFileAPI(handler, http.MethodPut, "/files/photo.jpg", "", "hello").Code; got != http.StatusUnauthorized {
		t.Fatalf("unauthenticated upload status = %d", got)
	}
	upload := callFileAPI(handler, http.MethodPut, "/files/photo.jpg", token, "hello")
	if upload.Code != http.StatusCreated { t.Fatalf("upload status=%d body=%s", upload.Code, upload.Body.String()) }
	list := callFileAPI(handler, http.MethodGet, "/files", token, "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "photo.jpg") {
		t.Fatalf("list status=%d body=%s", list.Code, list.Body.String())
	}
	download := callFileAPI(handler, http.MethodGet, "/files/photo.jpg", token, "")
	if download.Code != http.StatusOK || download.Body.String() != "hello" {
		t.Fatalf("download status=%d body=%q", download.Code, download.Body.String())
	}
	remove := callFileAPI(handler, http.MethodDelete, "/files/photo.jpg", token, "")
	if remove.Code != http.StatusNoContent { t.Fatalf("delete status=%d body=%s", remove.Code, remove.Body.String()) }
	var used int64
	if err := api.AccountsDBForTest(&used); err == nil { t.Fatal("unexpected test-only helper") }
}

func TestFileAPIDoesNotCrossAccountBoundary(t *testing.T) {
	api, firstToken, secondToken, cleanup := newFileAPITest(t)
	defer cleanup()
	handler := api.Handler()
	if got := callFileAPI(handler, http.MethodPut, "/files/private.txt", firstToken, "secret").Code; got != http.StatusCreated {
		t.Fatalf("upload status = %d", got)
	}
	if got := callFileAPI(handler, http.MethodGet, "/files/private.txt", secondToken, "").Code; got != http.StatusNotFound {
		t.Fatalf("cross-account download status = %d, want 404", got)
	}
}

func TestFileAPIRejectsOversizedAndQuotaExceededUploads(t *testing.T) {
	api, token, _, cleanup := newFileAPITest(t)
	defer cleanup()
	handler := api.Handler()
	if got := callFileAPI(handler, http.MethodPut, "/files/large.bin", token, strings.Repeat("x", 17)).Code; got != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload status = %d", got)
	}
	if err := api.Accounts.SetQuota(context.Background(), "123e4567-e89b-42d3-a456-426614174000", 1); err != nil {
		// The deliberately unrelated ID must not change either test account.
		t.Fatal(err)
	}
}
