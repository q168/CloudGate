// Package storage implements the filesystem boundary for per-account files.
// Account IDs, not user-controlled paths, determine directory names.
package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
)

var (
	ErrInvalidAccountID = errors.New("invalid account ID")
	ErrInvalidFileName  = errors.New("invalid file name")
	ErrFileExists       = errors.New("file already exists")
	uuidPattern         = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

// readDirFD enumerates entries from a duplicated directory descriptor. It
// does not resolve the directory again through its original pathname.
func readDirFD(fd int) ([]os.DirEntry, error) {
	dupFD, err := syscall.Dup(fd)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(dupFD)
	dir := os.NewFile(uintptr(dupFD), "directory-fd")
	if dir == nil {
		_ = syscall.Close(dupFD)
		return nil, errors.New("could not wrap directory descriptor")
	}
	defer dir.Close()
	return dir.ReadDir(-1)
}

// CleanupStagedUploads removes abandoned upload staging files after a clean
// service start. All traversal and unlink operations are relative to pinned
// directory descriptors; symlinks are never followed.
func (s *Store) CleanupStagedUploads() (int, error) {
	rootFD, err := syscall.Open(s.root, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return 0, fmt.Errorf("open storage root for cleanup: %w", err)
	}
	defer syscall.Close(rootFD)
	var rootStat syscall.Stat_t
	if err := syscall.Fstat(rootFD, &rootStat); err != nil {
		return 0, err
	}
	if rootStat.Mode&syscall.S_IFMT != syscall.S_IFDIR || rootStat.Mode&0077 != 0 {
		return 0, errors.New("storage root is not a private directory")
	}
	accounts, err := readDirFD(rootFD)
	if err != nil {
		return 0, fmt.Errorf("read storage root: %w", err)
	}

	removed := 0
	for _, accountEntry := range accounts {
		accountID := accountEntry.Name()
		if !uuidPattern.MatchString(accountID) {
			continue
		}
		accountFD, err := syscall.Openat(rootFD, accountID, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
			continue
		}
		if err != nil {
			return removed, fmt.Errorf("open account storage directory: %w", err)
		}
		var accountStat syscall.Stat_t
		if err := syscall.Fstat(accountFD, &accountStat); err != nil {
			_ = syscall.Close(accountFD)
			return removed, err
		}
		if accountStat.Mode&syscall.S_IFMT != syscall.S_IFDIR || accountStat.Mode&0077 != 0 {
			_ = syscall.Close(accountFD)
			return removed, errors.New("account storage directory is not private")
		}
		entries, err := readDirFD(accountFD)
		if err != nil {
			_ = syscall.Close(accountFD)
			return removed, fmt.Errorf("read account storage directory: %w", err)
		}
		dirChanged := false
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, ".upload-") {
				continue
			}
			fileFD, err := syscall.Openat(accountFD, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
			if errors.Is(err, syscall.ENOENT) {
				continue
			}
			if errors.Is(err, syscall.ELOOP) {
				continue
			}
			if err != nil {
				_ = syscall.Close(accountFD)
				return removed, fmt.Errorf("open upload staging entry: %w", err)
			}
			var fileStat syscall.Stat_t
			statErr := syscall.Fstat(fileFD, &fileStat)
			_ = syscall.Close(fileFD)
			if statErr != nil {
				_ = syscall.Close(accountFD)
				return removed, fmt.Errorf("inspect upload staging entry: %w", statErr)
			}
			if fileStat.Mode&syscall.S_IFMT != syscall.S_IFREG {
				continue
			}
			if err := syscall.Unlinkat(accountFD, name); err != nil && !errors.Is(err, syscall.ENOENT) {
				_ = syscall.Close(accountFD)
				return removed, fmt.Errorf("remove abandoned upload staging file: %w", err)
			}
			removed++
			dirChanged = true
		}
		if dirChanged {
			if err := syncDirectoryFD(accountFD); err != nil {
				_ = syscall.Close(accountFD)
				return removed, fmt.Errorf("sync cleaned account directory: %w", err)
			}
		}
		_ = syscall.Close(accountFD)
	}
	return removed, nil
}

// Store roots all user files beneath a pre-existing private persistent mount.
// The caller must verify the mount before constructing a Store.
type Store struct {
	root         string
	accountLocks [64]sync.Mutex
}

// lockAccount serializes mutations within one account while allowing unrelated
// accounts to make progress concurrently in the common case. The fixed stripe array is bounded; hash collisions can serialize unrelated accounts.
func (s *Store) lockAccount(accountID string) func() {
	index := 0
	for i := 0; i < len(accountID); i++ {
		index = (index*31 + int(accountID[i])) % len(s.accountLocks)
	}
	lock := &s.accountLocks[index]
	lock.Lock()
	return lock.Unlock
}

func New(root string) (*Store, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, errors.New("storage root must be an absolute, clean path")
	}
	info, err := os.Lstat(root)
	if err != nil {
		return nil, fmt.Errorf("inspect storage root: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, errors.New("storage root must be a real directory")
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("storage root must be private (0700 or stricter)")
	}
	return &Store{root: root}, nil
}

func validName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.TrimSpace(name) != name {
		return false
	}
	if strings.ContainsAny(name, "/\\\\\x00") || filepath.Base(name) != name || filepath.Clean(name) != name {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (s *Store) openUserDirFD(accountID string, create bool) (int, error) {
	if !uuidPattern.MatchString(accountID) {
		return -1, ErrInvalidAccountID
	}
	rootFD, err := syscall.Open(s.root, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("open storage root: %w", err)
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(rootFD, &st); err != nil {
		syscall.Close(rootFD)
		return -1, err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR || st.Mode&0077 != 0 {
		syscall.Close(rootFD)
		return -1, errors.New("storage root is not a private directory")
	}
	if create {
		err := syscall.Mkdirat(rootFD, accountID, 0700)
		if err != nil && !errors.Is(err, syscall.EEXIST) {
			syscall.Close(rootFD)
			return -1, fmt.Errorf("create account directory: %w", err)
		}
		if syncErr := syscall.Fsync(rootFD); syncErr != nil {
			syscall.Close(rootFD)
			return -1, fmt.Errorf("sync storage root after account directory creation: %w", syncErr)
		}
	}
	accountFD, err := syscall.Openat(rootFD, accountID, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	syscall.Close(rootFD)
	if err != nil {
		return -1, fmt.Errorf("open account directory: %w", err)
	}
	if err := syscall.Fstat(accountFD, &st); err != nil {
		syscall.Close(accountFD)
		return -1, err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR || st.Mode&0077 != 0 {
		syscall.Close(accountFD)
		return -1, errors.New("account directory is not private")
	}
	return accountFD, nil
}

func syncDirectoryFD(fd int) error {
	if err := syscall.Fsync(fd); err != nil {
		return fmt.Errorf("sync directory: %w", err)
	}
	return nil
}

// ErrStorageStateUncertain means a file operation failed and its rollback
// could not be durably confirmed. Callers must retain any quota reservation
// and let startup reconciliation determine the actual on-disk usage.
var ErrStorageStateUncertain = errors.New("storage state is uncertain")

// CreateFile creates a new regular file without following symlinks or
// overwriting an existing name. On ordinary errors it removes the partial
// file and syncs the directory before returning. If rollback cannot be
// confirmed, it returns ErrStorageStateUncertain and callers must retain quota.
func (s *Store) CreateFile(accountID, name string, src io.Reader) (int64, error) {
	if !validName(name) {
		return 0, ErrInvalidFileName
	}
	unlock := s.lockAccount(accountID)
	defer unlock()
	if src == nil {
		return 0, errors.New("file source is required")
	}
	dirFD, err := s.openUserDirFD(accountID, true)
	if err != nil {
		return 0, err
	}
	defer syscall.Close(dirFD)
	return createFileAt(dirFD, name, src, syncDirectoryFD)
}

func createFileAt(dirFD int, name string, src io.Reader, syncDir func(int) error) (int64, error) {
	fd, err := syscall.Openat(dirFD, name, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		if errors.Is(err, syscall.EEXIST) {
			return 0, ErrFileExists
		}
		return 0, fmt.Errorf("create account file: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	n, copyErr := io.Copy(file, src)
	if copyErr == nil {
		copyErr = file.Sync()
	}
	closeErr := file.Close()

	var operationErr error
	if copyErr != nil {
		operationErr = fmt.Errorf("write account file: %w", copyErr)
	} else if closeErr != nil {
		operationErr = fmt.Errorf("close account file: %w", closeErr)
	} else if err := syncDir(dirFD); err != nil {
		operationErr = fmt.Errorf("sync created account file: %w", err)
	} else {
		return n, nil
	}

	if unlinkErr := syscall.Unlinkat(dirFD, name); unlinkErr != nil && !errors.Is(unlinkErr, syscall.ENOENT) {
		return n, fmt.Errorf("%w: %v; remove partial file: %v", ErrStorageStateUncertain, operationErr, unlinkErr)
	}
	if syncErr := syncDir(dirFD); syncErr != nil {
		return n, fmt.Errorf("%w: %v; sync rollback: %v", ErrStorageStateUncertain, operationErr, syncErr)
	}
	return n, operationErr
}

// OpenFile opens only regular files and refuses to follow a final-component
// symlink. The account directory is private and never derived from user input
// other than a validated UUID.
func (s *Store) OpenFile(accountID, name string) (*os.File, error) {
	if !validName(name) {
		return nil, ErrInvalidFileName
	}
	dirFD, err := s.openUserDirFD(accountID, false)
	if err != nil {
		return nil, err
	}
	defer syscall.Close(dirFD)
	fd, err := syscall.Openat(dirFD, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open account file: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		if err != nil {
			return nil, fmt.Errorf("inspect account file: %w", err)
		}
		return nil, errors.New("account file is not a regular file")
	}
	return file, nil
}

// RemoveFile deletes a regular file and returns its measured size. The
// per-account mutation lock is held until the operation is durably synced.
func (s *Store) RemoveFile(accountID, name string) (int64, error) {
	return s.RemoveFileWithCallback(accountID, name, nil)
}

// RemoveFileWithCallback keeps the account mutation lock held while afterRemove
// updates the corresponding quota record. This closes the gap where a new
// upload could reserve quota after the file disappeared but before its old
// usage was released. If the callback fails, the file remains deleted and the
// caller must retain the charge; startup reconciliation repairs the overcount.
func (s *Store) RemoveFileWithCallback(accountID, name string, afterRemove func(int64) error) (int64, error) {
	if !validName(name) {
		return 0, ErrInvalidFileName
	}
	unlock := s.lockAccount(accountID)
	defer unlock()
	dirFD, err := s.openUserDirFD(accountID, false)
	if err != nil {
		return 0, err
	}
	defer syscall.Close(dirFD)
	fd, err := syscall.Openat(dirFD, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return 0, fmt.Errorf("open account file for deletion: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	info, statErr := file.Stat()
	_ = file.Close()
	if statErr != nil {
		return 0, statErr
	}
	if !info.Mode().IsRegular() {
		return 0, errors.New("refusing to delete a non-regular account file")
	}
	if err := syscall.Unlinkat(dirFD, name); err != nil {
		return 0, fmt.Errorf("delete account file: %w", err)
	}
	if err := syncDirectoryFD(dirFD); err != nil {
		return info.Size(), fmt.Errorf("file removed but directory sync failed: %w", err)
	}
	if info.Size() > 0 && afterRemove != nil {
		if err := afterRemove(info.Size()); err != nil {
			return info.Size(), fmt.Errorf("file deleted but quota reconciliation is required: %w", err)
		}
	}
	return info.Size(), nil
}

// DeleteFile removes a regular file without exposing its size to callers that
// do not maintain storage accounting.
func (s *Store) DeleteFile(accountID, name string) error {
	_, err := s.RemoveFile(accountID, name)
	return err
}
