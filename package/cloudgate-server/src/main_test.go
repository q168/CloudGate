package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type fakeReadinessDB struct {
	err error
	calls int
}

func (db *fakeReadinessDB) PingContext(context.Context) error {
	db.calls++
	return db.err
}

func TestReadinessHandlerRejectsUninitializedServices(t *testing.T) {
	db := &fakeReadinessDB{}
	handler := readinessHandler("/missing", "/missing/mountinfo", false, db)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want 503", recorder.Code)
	}
	if db.calls != 0 {
		t.Fatalf("database ping calls=%d, want 0 before initialization", db.calls)
	}
}

func TestReadinessHandlerRejectsMissingPersistentMount(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "cloudgate")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	db := &fakeReadinessDB{}
	handler := readinessHandler(dataDir, writeMountInfo(t, ""), true, db)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want 503", recorder.Code)
	}
	if db.calls != 0 {
		t.Fatalf("database ping calls=%d, want 0 when mount is absent", db.calls)
	}
}

func TestReadinessHandlerRejectsDatabaseFailure(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "cloudgate")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	mountInfo := writeMountInfo(t, "36 25 8:1 / "+dataDir+" rw - ext4 /dev/sda1 rw\n")
	db := &fakeReadinessDB{err: errors.New("database unavailable")}
	handler := readinessHandler(dataDir, mountInfo, true, db)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want 503", recorder.Code)
	}
	if db.calls != 1 {
		t.Fatalf("database ping calls=%d, want 1", db.calls)
	}
}

func TestReadinessHandlerReturnsReadyOnlyAfterAllChecks(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "cloudgate")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	mountInfo := writeMountInfo(t, "36 25 8:1 / "+dataDir+" rw - ext4 /dev/sda1 rw\n")
	db := &fakeReadinessDB{}
	handler := readinessHandler(dataDir, mountInfo, true, db)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "ready\n" {
		t.Fatalf("status=%d body=%q, want 200 and ready newline", recorder.Code, recorder.Body.String())
	}
	if db.calls != 1 {
		t.Fatalf("database ping calls=%d, want 1", db.calls)
	}
}
