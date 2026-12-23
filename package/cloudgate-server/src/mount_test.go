package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMountInfo(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mountinfo")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestVerifyPersistentMountRequiresExactMountPoint(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "cloudgate")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		mountInfo string
		wantErr   bool
	}{
		{name: "exact mount point", mountInfo: "36 25 8:1 / " + dataDir + " rw,relatime - ext4 /dev/sda1 rw\n"},
		{name: "parent mount is not enough", mountInfo: "36 25 8:1 / " + root + " rw,relatime - ext4 /dev/sda1 rw\n", wantErr: true},
		{name: "similar prefix is not enough", mountInfo: "36 25 8:1 / " + dataDir + "-backup rw,relatime - ext4 /dev/sda1 rw\n", wantErr: true},
		{name: "empty mount table", mountInfo: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := verifyPersistentMount(dataDir, writeMountInfo(t, tt.mountInfo))
			if (err != nil) != tt.wantErr {
				t.Fatalf("verifyPersistentMount() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestVerifyPersistentMountRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "cloudgate")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := verifyPersistentMount(link, writeMountInfo(t, "36 25 8:1 / "+target+" rw - ext4 /dev/sda1 rw\n")); err == nil {
		t.Fatal("expected symlink data directory to be rejected")
	}
}

func TestVerifyPersistentMountUnescapesMountPoint(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "cloud gate")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	escaped := strings.ReplaceAll(dataDir, " ", "\\040")
	if err := verifyPersistentMount(dataDir, writeMountInfo(t, "36 25 8:1 / "+escaped+" rw - ext4 /dev/sda1 rw\n")); err != nil {
		t.Fatalf("expected escaped exact mount point to pass, got %v", err)
	}
}

func TestVerifyPersistentMountRequiresCleanAbsolutePath(t *testing.T) {
	mountInfo := writeMountInfo(t, "")
	for _, path := range []string{"relative/path", "/mnt/../mnt/cloudgate"} {
		if err := verifyPersistentMount(path, mountInfo); err == nil {
			t.Errorf("expected path %q to be rejected", path)
		}
	}
}

func TestPersistentMountGuardRejectsUnmountedStorage(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "cloudgate")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { called = true; w.WriteHeader(http.StatusNoContent) })
	guard := persistentMountGuard(dataDir, writeMountInfo(t, ""), next)
	recorder := httptest.NewRecorder()
	guard.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/files", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
	if called {
		t.Fatal("stateful handler ran without persistent mount")
	}
}

func TestPersistentMountGuardAllowsExactPrivateMount(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "cloudgate")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	mountInfo := writeMountInfo(t, "36 25 8:1 / "+dataDir+" rw - ext4 /dev/sda1 rw\\n")
	called := false
	guard := persistentMountGuard(dataDir, mountInfo, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { called = true; w.WriteHeader(http.StatusNoContent) }))
	recorder := httptest.NewRecorder()
	guard.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/files", nil))
	if recorder.Code != http.StatusNoContent || !called {
		t.Fatalf("status=%d called=%v", recorder.Code, called)
	}
}

func TestPersistentMountGuardRejectsReplacementMount(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "cloudgate")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	mountInfo := writeMountInfo(t, "36 25 8:1 / "+dataDir+" rw - ext4 /dev/sda1 rw\n")
	called := false
	guard := persistentMountGuard(dataDir, mountInfo, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { called = true }))
	if err := os.WriteFile(mountInfo, []byte("91 25 8:2 / "+dataDir+" rw - ext4 /dev/sdb1 rw\n"), 0600); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	guard.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/files", nil))
	if recorder.Code != http.StatusServiceUnavailable || called {
		t.Fatalf("status=%d called=%v, want fail-closed", recorder.Code, called)
	}
}
