package storage

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestSaveFileReservesExactBytesAndListsMetadata(t *testing.T) {
	s := newTestStore(t)
	var reserved int64
	reserve := func(n int64) error { reserved += n; return nil }
	release := func(n int64) error { reserved -= n; return nil }
	n, err := s.SaveFile(testAccountA, "upload.bin", strings.NewReader("payload"), 32, reserve, release)
	if err != nil || n != 7 || reserved != 7 {
		t.Fatalf("save = %d, %v; reserved=%d", n, err, reserved)
	}
	files, err := s.ListFiles(testAccountA)
	if err != nil || len(files) != 1 || files[0].Name != "upload.bin" || files[0].Size != 7 {
		t.Fatalf("list = %#v, %v", files, err)
	}
}

func TestSaveFileLimitAndQuotaRollback(t *testing.T) {
	s := newTestStore(t)
	called := false
	_, err := s.SaveFile(testAccountA, "large.bin", strings.NewReader("12345"), 4,
		func(int64) error { called = true; return nil }, func(int64) error { return nil })
	if err == nil || called {
		t.Fatal("oversized upload reached quota reservation")
	}
	assertNoStagingFiles(t, s)
	_, err = s.SaveFile(testAccountA, "blocked.bin", strings.NewReader("data"), 8,
		func(int64) error { return errors.New("quota denied") }, func(int64) error { return nil })
	if err == nil {
		t.Fatal("expected quota rejection")
	}
	if _, err := os.Stat(s.root + "/" + testAccountA + "/blocked.bin"); !os.IsNotExist(err) {
		t.Fatalf("quota-denied file exists: %v", err)
	}
	assertNoStagingFiles(t, s)
}

func assertNoStagingFiles(t *testing.T, s *Store) {
	t.Helper()
	entries, err := os.ReadDir(s.root + "/" + testAccountA)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".upload-") {
			t.Fatalf("abandoned staging file remains: %q", entry.Name())
		}
	}
}

func TestSaveFileRollsBackReservationWhenPublishFails(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreateFile(testAccountA, "exists", strings.NewReader("old")); err != nil {
		t.Fatal(err)
	}
	var reserved int64
	_, err := s.SaveFile(testAccountA, "exists", strings.NewReader("new"), 8,
		func(n int64) error { reserved += n; return nil },
		func(n int64) error { reserved -= n; return nil })
	if err != ErrFileExists || reserved != 0 {
		t.Fatalf("err=%v reserved=%d", err, reserved)
	}
}

func TestSaveFileUsesAndRemovesDescriptorAnchoredStagingFile(t *testing.T) {
	s := newTestStore(t)
	var reserved int64
	n, err := s.SaveFile(testAccountA, "anchored.bin", strings.NewReader("descriptor-data"), 64,
		func(size int64) error { reserved += size; return nil },
		func(size int64) error { reserved -= size; return nil })
	if err != nil || n != int64(len("descriptor-data")) || reserved != n {
		t.Fatalf("save = %d, %v; reserved=%d", n, err, reserved)
	}
	entries, err := os.ReadDir(s.root + "/" + testAccountA)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".upload-") {
			t.Fatalf("staging file remains after successful publication: %q", entry.Name())
		}
	}
	if _, err := os.Stat(s.root + "/" + testAccountA + "/anchored.bin"); err != nil {
		t.Fatalf("published file missing: %v", err)
	}
}

func TestSaveFileRejectsEmptyFile(t *testing.T) {
	s := newTestStore(t)
	reserved := false
	_, err := s.SaveFile(testAccountA, "empty.bin", strings.NewReader(""), 8,
		func(int64) error { reserved = true; return nil },
		func(int64) error { return nil })
	if err != ErrEmptyUpload {
		t.Fatalf("error = %v, want ErrEmptyUpload", err)
	}
	if reserved {
		t.Fatal("empty file reached quota reservation")
	}
}

func TestFailedUploadPublicationRetainsQuotaWhenStagingCleanupIsUncertain(t *testing.T) {
	released := false
	err := rollbackFailedUploadPublication(errors.New("publish I/O error"), 17,
		func() error { return syscall.EIO },
		func(int64) error { released = true; return nil })
	if !errors.Is(err, ErrStorageStateUncertain) {
		t.Fatalf("error = %v, want uncertain storage state", err)
	}
	if released {
		t.Fatal("quota was released before staging cleanup was durable")
	}
}

func TestFailedUploadPublicationReleasesQuotaAfterDurableCleanup(t *testing.T) {
	released := int64(0)
	err := rollbackFailedUploadPublication(os.ErrExist, 17,
		func() error { return nil },
		func(n int64) error { released = n; return nil })
	if err != ErrFileExists {
		t.Fatalf("error = %v, want ErrFileExists", err)
	}
	if released != 17 {
		t.Fatalf("released %d bytes, want 17", released)
	}
}
