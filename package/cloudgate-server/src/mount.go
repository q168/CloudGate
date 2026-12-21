package main

import (
	"bufio"
	"errors"
	"fmt"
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
