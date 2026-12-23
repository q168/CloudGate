package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
)

const testAccountA = "123e4567-e89b-42d3-a456-426614174000"
const testAccountB = "123e4567-e89b-42d3-a456-426614174001"

func newTestStore(t *testing.T) *Store {
	t.Helper()
	root := filepath.Join(t.TempDir(), "cloudgate")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCreateOpenAndIsolateAccounts(t *testing.T) {
	s := newTestStore(t)
	n, err := s.CreateFile(testAccountA, "photo.jpg", strings.NewReader("account-a"))
	if err != nil || n != int64(len("account-a")) {
		t.Fatalf("CreateFile() = %d, %v", n, err)
	}
	f, err := s.OpenFile(testAccountA, "photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil || string(got) != "account-a" {
		t.Fatalf("read = %q, %v", got, err)
	}
	if _, err := s.OpenFile(testAccountB, "photo.jpg"); err == nil {
		t.Fatal("another account unexpectedly read this file")
	}
	if err := s.DeleteFile(testAccountA, "photo.jpg"); err != nil {
		t.Fatal(err)
	}
}

func TestRejectUnsafeNamesAndAccountIDs(t *testing.T) {
	s := newTestStore(t)
	for _, name := range []string{"", ".", "..", "../escape", "a/b", "a\\\\b", " leading", "trailing ", "bad\x00name"} {
		if _, err := s.CreateFile(testAccountA, name, strings.NewReader("x")); err != ErrInvalidFileName {
			t.Errorf("name %q: expected ErrInvalidFileName, got %v", name, err)
		}
	}
	if _, err := s.CreateFile("../other", "file", strings.NewReader("x")); err != ErrInvalidAccountID {
		t.Fatalf("invalid account ID: %v", err)
	}
}

func TestCreateDoesNotOverwrite(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreateFile(testAccountA, "same", strings.NewReader("first")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFile(testAccountA, "same", strings.NewReader("second")); err != ErrFileExists {
		t.Fatalf("expected ErrFileExists, got %v", err)
	}
}

func TestRejectSymlinkedAccountDirectoryAndFile(t *testing.T) {
	s := newTestStore(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(s.root, testAccountA)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFile(testAccountA, "x", strings.NewReader("x")); err == nil {
		t.Fatal("accepted symlinked account directory")
	}
	_ = os.Remove(filepath.Join(s.root, testAccountA))
	if err := os.Mkdir(filepath.Join(s.root, testAccountA), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "victim"), filepath.Join(s.root, testAccountA, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenFile(testAccountA, "link"); err == nil {
		t.Fatal("opened symlinked file")
	}
	if err := s.DeleteFile(testAccountA, "link"); err == nil {
		t.Fatal("deleted symlink instead of refusing it")
	}
}

func TestNewRejectsNonPrivateRootAndSymlink(t *testing.T) {
	parent := t.TempDir()
	loose := filepath.Join(parent, "loose")
	if err := os.Mkdir(loose, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := New(loose); err == nil {
		t.Fatal("accepted non-private root")
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(filepath.Join(parent, "missing"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := New(link); err == nil {
		t.Fatal("accepted symlink root")
	}
}

func TestRemoveFileReturnsExactSize(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreateFile(testAccountA, "remove.bin", strings.NewReader("123456")); err != nil {
		t.Fatal(err)
	}
	size, err := s.RemoveFile(testAccountA, "remove.bin")
	if err != nil || size != 6 {
		t.Fatalf("RemoveFile() = %d, %v", size, err)
	}
	if _, err := s.OpenFile(testAccountA, "remove.bin"); err == nil {
		t.Fatal("file still exists after removal")
	}
}

func TestRemoveFileWithCallbackRunsAfterDurableRemoval(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreateFile(testAccountA, "quota.bin", strings.NewReader("123456")); err != nil {
		t.Fatal(err)
	}
	var released int64
	size, err := s.RemoveFileWithCallback(testAccountA, "quota.bin", func(n int64) error {
		if _, statErr := os.Stat(filepath.Join(s.root, testAccountA, "quota.bin")); !os.IsNotExist(statErr) {
			t.Fatalf("quota callback ran before file removal was visible: %v", statErr)
		}
		released += n
		return nil
	})
	if err != nil || size != 6 || released != 6 {
		t.Fatalf("remove=%d err=%v released=%d; want 6, nil, 6", size, err, released)
	}
}

func TestRemoveFileWithCallbackFailureKeepsFileDeleted(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreateFile(testAccountA, "quota-error.bin", strings.NewReader("123")); err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("database unavailable")
	size, err := s.RemoveFileWithCallback(testAccountA, "quota-error.bin", func(int64) error { return wantErr })
	if size != 3 || !errors.Is(err, wantErr) {
		t.Fatalf("remove=%d err=%v; want size 3 and callback error", size, err)
	}
	if _, statErr := os.Stat(filepath.Join(s.root, testAccountA, "quota-error.bin")); !os.IsNotExist(statErr) {
		t.Fatalf("file should remain deleted when quota callback fails: %v", statErr)
	}
}

func TestCleanupStagedUploadsRemovesOnlyRegularStagingFiles(t *testing.T) {
	s := newTestStore(t)
	accountDir := filepath.Join(s.root, testAccountA)
	if err := os.Mkdir(accountDir, 0700); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(accountDir, ".upload-abandoned")
	if err := os.WriteFile(stale, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(accountDir, "photo.jpg")
	if err := os.WriteFile(keep, []byte("user data"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(accountDir, ".upload-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	// A similarly named directory is not a staging file and must be preserved.
	stagingDir := filepath.Join(accountDir, ".upload-directory")
	if err := os.Mkdir(stagingDir, 0700); err != nil {
		t.Fatal(err)
	}
	// Invalid account directory names are outside the storage namespace.
	invalidDir := filepath.Join(s.root, "not-an-account")
	if err := os.Mkdir(invalidDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(invalidDir, ".upload-orphan"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	removed, err := s.CleanupStagedUploads()
	if err != nil || removed != 1 {
		t.Fatalf("cleanup = %d, %v; want 1 removal", removed, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale staging file remains: %v", err)
	}
	for _, path := range []string{keep, link, stagingDir, filepath.Join(invalidDir, ".upload-orphan")} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("cleanup unexpectedly removed %q: %v", path, err)
		}
	}
}

func TestMeasureUsageCountsAllRegularFilesButNotStagingOrSymlinks(t *testing.T) {
	s := newTestStore(t)
	dir := filepath.Join(s.root, testAccountA)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"visible.txt":   "1234",
		"bad\x01name":   "123456",
		".upload-stale": "partial-data",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("not-accounted"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0700); err != nil {
		t.Fatal(err)
	}
	used, err := s.MeasureUsage(testAccountA)
	if err != nil {
		t.Fatal(err)
	}
	if used != 10 {
		t.Fatalf("measured usage = %d, want 10", used)
	}
}

func TestCreateFileRollsBackWhenDirectorySyncFails(t *testing.T) {
	s := newTestStore(t)
	dirFD, err := s.openUserDirFD(testAccountA, true)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(dirFD)

	calls := 0
	n, err := createFileAt(dirFD, "sync-failure.bin", strings.NewReader("payload"), func(int) error {
		calls++
		if calls == 1 {
			return syscall.EIO
		}
		return nil
	})
	if err == nil || errors.Is(err, ErrStorageStateUncertain) || n != 7 {
		t.Fatalf("createFileAt = %d, %v; expected ordinary sync error after successful rollback", n, err)
	}
	if calls != 2 {
		t.Fatalf("sync callback called %d times, want 2", calls)
	}
	if _, err := syscall.Openat(dirFD, "sync-failure.bin", syscall.O_RDONLY|syscall.O_NOFOLLOW, 0); !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("partial file remains after confirmed rollback: %v", err)
	}
}

func TestCreateFileReportsUncertainStateWhenRollbackSyncFails(t *testing.T) {
	s := newTestStore(t)
	dirFD, err := s.openUserDirFD(testAccountA, true)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(dirFD)

	calls := 0
	_, err = createFileAt(dirFD, "uncertain.bin", strings.NewReader("payload"), func(int) error {
		calls++
		return syscall.EIO
	})
	if !errors.Is(err, ErrStorageStateUncertain) {
		t.Fatalf("error = %v, want ErrStorageStateUncertain", err)
	}
	if calls != 2 {
		t.Fatalf("sync callback called %d times, want 2", calls)
	}
}

func TestOpenFileRejectsFIFOWithoutBlocking(t *testing.T) {
	s := newTestStore(t)
	dir := filepath.Join(s.root, testAccountA)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenFile(testAccountA, "pipe"); err == nil {
		t.Fatal("OpenFile accepted a FIFO as a regular file")
	}
}

func TestOpenAndRemoveUsePrivateDirectoryFD(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreateFile(testAccountA, "fd-safe.bin", strings.NewReader("payload")); err != nil {
		t.Fatal(err)
	}
	f, err := s.OpenFile(testAccountA, "fd-safe.bin")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil || string(got) != "payload" {
		t.Fatalf("read=%q err=%v", got, err)
	}
	n, err := s.RemoveFile(testAccountA, "fd-safe.bin")
	if err != nil || n != int64(len("payload")) {
		t.Fatalf("remove=%d err=%v", n, err)
	}
}

func TestAccountMutationLockSerializesSameAccount(t *testing.T) {
	s := newTestStore(t)
	var inside atomic.Int32
	var violations atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := s.lockAccount(testAccountA)
			defer unlock()
			if inside.Add(1) != 1 {
				violations.Add(1)
			}
			inside.Add(-1)
		}()
	}
	wg.Wait()
	if got := violations.Load(); got != 0 {
		t.Fatalf("same-account mutations overlapped %d times", got)
	}
}
