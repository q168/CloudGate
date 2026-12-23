package storage

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var (
	ErrUploadTooLarge = errors.New("upload exceeds size limit")
	ErrEmptyUpload    = errors.New("empty uploads are not allowed")
)

// FileInfo is a safe metadata view; it never exposes an on-disk path.
type FileInfo struct {
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

// SaveFile stages and publishes an upload relative to a pinned account
// directory descriptor. The staging file and final name therefore remain
// anchored to the same directory even if a path component is replaced.
func (s *Store) SaveFile(accountID, name string, src io.Reader, maxBytes int64, reserve func(int64) error, release func(int64) error) (written int64, retErr error) {
	if !validName(name) {
		return 0, ErrInvalidFileName
	}
	unlock := s.lockAccount(accountID)
	defer unlock()
	if src == nil || maxBytes <= 0 || maxBytes == int64(^uint64(0)>>1) || reserve == nil || release == nil {
		return 0, errors.New("source, positive size limit, and quota callbacks are required")
	}

	dirFD, err := s.openUserDirFD(accountID, true)
	if err != nil {
		return 0, err
	}
	defer syscall.Close(dirFD)

	var tmpName string
	tmpFD := -1
	for attempt := 0; attempt < 8; attempt++ {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return 0, fmt.Errorf("generate upload staging name: %w", err)
		}
		tmpName = ".upload-" + hex.EncodeToString(random[:])
		tmpFD, err = syscall.Openat(dirFD, tmpName, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EEXIST) {
			return 0, fmt.Errorf("create upload staging file: %w", err)
		}
	}
	if tmpFD < 0 || err != nil {
		return 0, errors.New("could not allocate a unique upload staging file")
	}

	stagingExists := true
	cleanupStage := func() error {
		if !stagingExists {
			return nil
		}
		if err := syscall.Unlinkat(dirFD, tmpName); err != nil && !errors.Is(err, syscall.ENOENT) {
			return err
		}
		stagingExists = false
		return syncDirectoryFD(dirFD)
	}
	defer func() {
		if stagingExists {
			if cleanupErr := cleanupStage(); cleanupErr != nil {
				if retErr == nil {
					retErr = fmt.Errorf("%w: remove abandoned upload staging file: %v", ErrStorageStateUncertain, cleanupErr)
				} else {
					retErr = fmt.Errorf("%w: upload failed (%v); staging cleanup also failed: %v", ErrStorageStateUncertain, retErr, cleanupErr)
				}
			}
		}
	}()

	tmp := os.NewFile(uintptr(tmpFD), tmpName)
	n, copyErr := io.Copy(tmp, io.LimitReader(src, maxBytes+1))
	if n > maxBytes {
		copyErr = ErrUploadTooLarge
	}
	if copyErr == nil {
		copyErr = tmp.Sync()
	}
	closeErr := tmp.Close()
	if copyErr != nil {
		return n, fmt.Errorf("stage upload: %w", copyErr)
	}
	if closeErr != nil {
		return n, fmt.Errorf("close staged upload: %w", closeErr)
	}
	if n == 0 {
		return 0, ErrEmptyUpload
	}
	if err := reserve(n); err != nil {
		return n, err
	}

	// /proc/self/fd resolves the already-open directory descriptor. Both
	// operands are thus anchored to dirFD; os.Link provides no-replace
	// publication semantics (EEXIST) without exposing a mutable directory path.
	dirFDPath := "/proc/self/fd/" + strconv.Itoa(dirFD)
	source := dirFDPath + "/" + tmpName
	target := dirFDPath + "/" + name
	if err := os.Link(source, target); err != nil {
		return n, rollbackFailedUploadPublication(err, n, cleanupStage, release)
	}

	// Once the final link exists, retain the quota reservation on any
	// uncertain cleanup/durability error. Startup cleanup can remove a
	// leftover staging name; reconciliation measures the published file.
	if err := syscall.Unlinkat(dirFD, tmpName); err != nil {
		return n, fmt.Errorf("published upload but could not remove staging name: %w", err)
	}
	stagingExists = false
	if err := syncDirectoryFD(dirFD); err != nil {
		removeErr := syscall.Unlinkat(dirFD, name)
		if removeErr == nil {
			if syncErr := syncDirectoryFD(dirFD); syncErr == nil {
				if releaseErr := release(n); releaseErr != nil {
					return n, fmt.Errorf("directory sync failed (%v); upload rollback quota release failed: %w", err, releaseErr)
				}
			} else {
				return n, fmt.Errorf("directory sync failed (%v); upload rollback sync failed: %w", err, syncErr)
			}
		} else {
			return n, fmt.Errorf("directory sync failed (%v); published upload could not be removed: %w", err, removeErr)
		}
		return n, fmt.Errorf("sync published upload: %w", err)
	}
	return n, nil
}

// ListFiles returns metadata for regular files only; internal staging files
// are never exposed. Every entry is opened relative to the pinned directory
// descriptor with O_NOFOLLOW, so symlinks are skipped rather than followed.
func (s *Store) ListFiles(accountID string) ([]FileInfo, error) {
	dirFD, err := s.openUserDirFD(accountID, false)
	if errors.Is(err, os.ErrNotExist) {
		return []FileInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer syscall.Close(dirFD)
	entries, err := readDirFD(dirFD)
	if err != nil {
		return nil, fmt.Errorf("list account files: %w", err)
	}
	result := make([]FileInfo, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".upload-") || !validName(name) {
			continue
		}
		fd, err := syscall.Openat(dirFD, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ELOOP) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("open account entry: %w", err)
		}
		file := os.NewFile(uintptr(fd), name)
		info, statErr := file.Stat()
		closeErr := file.Close()
		if statErr != nil {
			return nil, fmt.Errorf("inspect account file: %w", statErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close account file: %w", closeErr)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		result = append(result, FileInfo{Name: name, Size: info.Size(), ModifiedAt: info.ModTime().UTC()})
	}
	return result, nil
}

// MeasureUsage counts every regular, non-staging file in an account directory.
// Unlike ListFiles, it deliberately does not filter by user-visible filename,
// so unexpected regular files cannot silently escape quota reconciliation.
func (s *Store) MeasureUsage(accountID string) (int64, error) {
	dirFD, err := s.openUserDirFD(accountID, false)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer syscall.Close(dirFD)
	entries, err := readDirFD(dirFD)
	if err != nil {
		return 0, fmt.Errorf("read account directory for usage measurement: %w", err)
	}
	var total int64
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".upload-") {
			continue
		}
		fd, err := syscall.Openat(dirFD, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ELOOP) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("open account entry for usage measurement: %w", err)
		}
		file := os.NewFile(uintptr(fd), name)
		info, statErr := file.Stat()
		closeErr := file.Close()
		if statErr != nil {
			return 0, fmt.Errorf("inspect account entry for usage measurement: %w", statErr)
		}
		if closeErr != nil {
			return 0, fmt.Errorf("close account entry after usage measurement: %w", closeErr)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if info.Size() < 0 || total > int64(^uint64(0)>>1)-info.Size() {
			return 0, errors.New("account storage usage overflow")
		}
		total += info.Size()
	}
	return total, nil
}

// rollbackFailedUploadPublication releases quota only after the staging file
// has been removed and its directory entry durably synced. On uncertain
// cleanup, retaining the reservation avoids unaccounted persistent bytes.
func rollbackFailedUploadPublication(publishErr error, size int64, cleanup func() error, release func(int64) error) error {
	if cleanupErr := cleanup(); cleanupErr != nil {
		return fmt.Errorf("%w: publish upload failed (%v); staging cleanup failed and quota reservation was retained: %v", ErrStorageStateUncertain, publishErr, cleanupErr)
	}
	if releaseErr := release(size); releaseErr != nil {
		return fmt.Errorf("publish upload failed (%v) and quota rollback failed: %w", publishErr, releaseErr)
	}
	if errors.Is(publishErr, os.ErrExist) {
		return ErrFileExists
	}
	return fmt.Errorf("publish upload: %w", publishErr)
}
