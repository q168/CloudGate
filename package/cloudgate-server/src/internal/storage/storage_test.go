package storage

import (
	"io"
	"os"
	"path/filepath"
	"strings"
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
