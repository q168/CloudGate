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

func testMountIdentity(t *testing.T, dataDir, mountInfo string) string {
	t.Helper()
	identity, err := persistentMountIdentity(dataDir, mountInfo)
	if err != nil {
		t.Fatalf("persistentMountIdentity() error = %v", err)
	}
	return identity
}

type fakeReadinessDB struct {
	err   error
	calls int
}

func (db *fakeReadinessDB) PingContext(context.Context) error {
	db.calls++
	return db.err
}

func TestReadinessHandlerRejectsUninitializedServices(t *testing.T) {
	db := &fakeReadinessDB{}
	handler := readinessHandler("/missing", "/missing/mountinfo", "", false, db)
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
	handler := readinessHandler(dataDir, writeMountInfo(t, ""), "expected-mounted-device", true, db)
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
	handler := readinessHandler(dataDir, mountInfo, testMountIdentity(t, dataDir, mountInfo), true, db)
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
	handler := readinessHandler(dataDir, mountInfo, testMountIdentity(t, dataDir, mountInfo), true, db)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "ready\n" {
		t.Fatalf("status=%d body=%q, want 200 and ready newline", recorder.Code, recorder.Body.String())
	}
	if db.calls != 1 {
		t.Fatalf("database ping calls=%d, want 1", db.calls)
	}
}

func TestReadinessHandlerRejectsReplacementMount(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "cloudgate")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	mountInfo := writeMountInfo(t, "36 25 8:1 / "+dataDir+" rw - ext4 /dev/sda1 rw\n")
	expected := testMountIdentity(t, dataDir, mountInfo)
	db := &fakeReadinessDB{}
	handler := readinessHandler(dataDir, mountInfo, expected, true, db)
	if err := os.WriteFile(mountInfo, []byte("91 25 8:2 / "+dataDir+" rw - ext4 /dev/sdb1 rw\n"), 0600); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want 503 for replacement mount", recorder.Code)
	}
	if db.calls != 0 {
		t.Fatalf("database ping calls=%d, want 0 for replacement mount", db.calls)
	}
}

func TestMountIdentityRequiresRestart(t *testing.T) {
	mountErr := errors.New("mount absent")
	tests := []struct {
		name     string
		expected string
		current  string
		err      error
		want     bool
	}{
		{name: "same mount remains", expected: "mount-a", current: "mount-a", want: false},
		{name: "replacement mount", expected: "mount-a", current: "mount-b", want: true},
		{name: "mount disappeared", expected: "mount-a", err: mountErr, want: true},
		{name: "missing at startup remains missing", want: false},
		{name: "mount appears after missing startup", current: "mount-a", want: true},
		{name: "still missing after missing startup", err: mountErr, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mountIdentityRequiresRestart(tt.expected, tt.current, tt.err); got != tt.want {
				t.Fatalf("mountIdentityRequiresRestart()=%v, want %v", got, tt.want)
			}
		})
	}
}
