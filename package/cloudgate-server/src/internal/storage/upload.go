package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

var (
	ErrUploadTooLarge = errors.New("upload exceeds size limit")
	ErrEmptyUpload = errors.New("empty uploads are not allowed")
)

// FileInfo is a safe metadata view; it never exposes an on-disk path.
type FileInfo struct {
	Name string `json:"name"`
	Size int64 `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

// SaveFile stages an upload inside the account directory, enforces maxBytes,
// reserves the exact quota only after the byte count is known, then publishes
// it atomically without replacing an existing file. release compensates a
// failed publish after a successful reserve.
func (s *Store) SaveFile(accountID, name string, src io.Reader, maxBytes int64, reserve func(int64) error, release func(int64) error) (int64, error) {
	if !validName(name) { return 0, ErrInvalidFileName }
	if src == nil || maxBytes <= 0 || reserve == nil || release == nil {
		return 0, errors.New("source, positive size limit, and quota callbacks are required")
	}
	dir, err := s.userDir(accountID, true)
	if err != nil { return 0, err }
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil { return 0, fmt.Errorf("create upload staging file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return 0, err }
	n, copyErr := io.Copy(tmp, io.LimitReader(src, maxBytes+1))
	if n > maxBytes { copyErr = ErrUploadTooLarge }
	if copyErr == nil { copyErr = tmp.Sync() }
	closeErr := tmp.Close()
	if copyErr != nil { return n, fmt.Errorf("stage upload: %w", copyErr) }
	if closeErr != nil { return n, fmt.Errorf("close staged upload: %w", closeErr) }
	if n == 0 { return 0, ErrEmptyUpload }
	if err := reserve(n); err != nil { return n, err }
	target := filepath.Join(dir, name)
	if err := os.Link(tmpName, target); err != nil {
		releaseErr := release(n)
		if errors.Is(err, os.ErrExist) {
			if releaseErr != nil { return n, fmt.Errorf("file already exists and quota rollback failed: %w", releaseErr) }
			return n, ErrFileExists
		}
		if releaseErr != nil { return n, fmt.Errorf("publish upload failed (%v) and quota rollback failed: %w", err, releaseErr) }
		return n, fmt.Errorf("publish upload: %w", err)
	}
	// Remove the staging name before syncing the directory so a successful
	// return leaves only the published name durably recorded.
	if err := os.Remove(tmpName); err != nil {
		return n, fmt.Errorf("published upload but could not remove staging name: %w", err)
	}
	if err := syncDirectory(dir); err != nil {
		// Roll back the published name. Release quota only when removal and its
		// directory sync succeed; otherwise retain the charge conservatively.
		removeErr := os.Remove(target)
		if removeErr == nil {
			if syncErr := syncDirectory(dir); syncErr == nil {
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
// are never exposed. Symlinks and directories are skipped.
func (s *Store) ListFiles(accountID string) ([]FileInfo, error) {
	dir, err := s.userDir(accountID, false)
	if errors.Is(err, os.ErrNotExist) { return []FileInfo{}, nil }
	if err != nil { return nil, err }
	entries, err := os.ReadDir(dir)
	if err != nil { return nil, fmt.Errorf("list account files: %w", err) }
	result := make([]FileInfo, 0, len(entries))
	for _, entry := range entries {
		if len(entry.Name()) >= 8 && entry.Name()[:8] == ".upload-" { continue }
		if !validName(entry.Name()) { continue }
		info, err := entry.Info()
		if err != nil { return nil, fmt.Errorf("inspect account file: %w", err) }
		if !info.Mode().IsRegular() { continue }
		result = append(result, FileInfo{Name: entry.Name(), Size: info.Size(), ModifiedAt: info.ModTime().UTC()})
	}
	return result, nil
}


// MeasureUsage counts every regular, non-staging file in an account directory.
// Unlike ListFiles, it deliberately does not filter by user-visible filename,
// so unexpected regular files cannot silently escape quota reconciliation.
func (s *Store) MeasureUsage(accountID string) (int64, error) {
	dir, err := s.userDir(accountID, false)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, fmt.Errorf("read account directory for usage measurement: %w", err)
	}
	var total int64
	for _, entry := range entries {
		if len(entry.Name()) >= 8 && entry.Name()[:8] == ".upload-" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return 0, fmt.Errorf("inspect account entry for usage measurement: %w", err)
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
