package main

import (
	"bufio"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// verifyPersistentMount fails closed unless dataDir is a real directory and
// appears as an exact mount point in mountInfoPath. A plain directory on the
// router overlay must never be mistaken for persistent user storage.
func verifyPersistentMount(dataDir, mountInfoPath string) error {
	if !filepath.IsAbs(dataDir) || filepath.Clean(dataDir) != dataDir {
		return errors.New("data directory must be an absolute, clean path")
	}
	info, err := os.Lstat(dataDir)
	if err != nil {
		return fmt.Errorf("inspect data directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("data directory must be a real directory, not a symlink")
	}

	file, err := os.Open(mountInfoPath)
	if err != nil {
		return fmt.Errorf("open mount table: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		fields := strings.Fields(line)
		if len(fields) < 7 {
			continue
		}
		separator := -1
		for i, field := range fields {
			if field == "-" {
				separator = i
				break
			}
		}
		if separator < 6 || separator+2 >= len(fields) {
			continue
		}
		mountPoint := unescapeMountField(fields[4])
		if mountPoint == dataDir {
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read mount table: %w", err)
	}
	return errors.New("data directory is not an exact mount point")
}

func persistentMountIdentity(dataDir, mountInfoPath string) (string, error) {
	if err := verifyPersistentMount(dataDir, mountInfoPath); err != nil {
		return "", err
	}
	file, err := os.Open(mountInfoPath)
	if err != nil {
		return "", fmt.Errorf("open mount table: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 7 {
			continue
		}
		separator := -1
		for i, field := range fields {
			if field == "-" {
				separator = i
				break
			}
		}
		if separator < 6 || separator+2 >= len(fields) || unescapeMountField(fields[4]) != dataDir {
			continue
		}
		return strings.Join([]string{fields[0], fields[2], unescapeMountField(fields[3]), fields[4], fields[separator+1], unescapeMountField(fields[separator+2])}, "|"), nil
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read mount table: %w", err)
	}
	return "", errors.New("data directory is not an exact mount point")
}

// persistentMountGuard revalidates the exact persistent mount and its private
// directory permissions before every stateful API request. This prevents
// requests after a normal unmount from falling through to the overlay
// directory underneath the mount point. It deliberately fails closed.
func persistentMountGuard(dataDir, mountInfoPath string, next http.Handler) http.Handler {
	expectedIdentity, startupErr := persistentMountIdentity(dataDir, mountInfoPath)
	if startupErr != nil {
		return persistentMountGuardForIdentity(dataDir, mountInfoPath, "", next)
	}
	return persistentMountGuardForIdentity(dataDir, mountInfoPath, expectedIdentity, next)
}

// persistentMountGuardForIdentity enforces the mount identity captured before
// database initialization. It must not silently adopt a replacement mount.
func persistentMountGuardForIdentity(dataDir, mountInfoPath, expectedIdentity string, next http.Handler) http.Handler {
	startupErr := error(nil)
	if expectedIdentity == "" {
		startupErr = errors.New("persistent mount identity was not established at startup")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		currentIdentity, err := persistentMountIdentity(dataDir, mountInfoPath)
		if startupErr != nil || err != nil || currentIdentity != expectedIdentity {
			http.Error(w, "persistent storage is not mounted", http.StatusServiceUnavailable)
			return
		}
		info, err := os.Lstat(dataDir)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			http.Error(w, "persistent storage is not secure", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Linux mountinfo escapes whitespace and backslashes using octal sequences.
func unescapeMountField(value string) string {
	replacer := strings.NewReplacer(
		"\\040", " ",
		"\\011", "\t",
		"\\012", "\n",
		"\\134", "\\",
	)
	return replacer.Replace(value)
}
