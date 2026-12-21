package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
)

// OpenSQLite opens a private SQLite database file below an already-mounted
// persistent directory. It intentionally does not create parent directories:
// callers must validate the persistent mount first so a missing disk cannot
// silently redirect account data into the router overlay.
func OpenSQLite(ctx context.Context, databasePath string) (*sql.DB, error) {
	if !filepath.IsAbs(databasePath) || filepath.Clean(databasePath) != databasePath {
		return nil, errors.New("database path must be an absolute, clean path")
	}
	parent := filepath.Dir(databasePath)
	parentInfo, err := os.Lstat(parent)
	if err != nil {
		return nil, fmt.Errorf("inspect database directory: %w", err)
	}
	if parentInfo.Mode()&os.ModeSymlink != 0 || !parentInfo.IsDir() {
		return nil, errors.New("database parent must be a real directory, not a symlink")
	}
	if parentInfo.Mode().Perm()&0022 != 0 {
		return nil, errors.New("database parent must not be group- or world-writable")
	}

	if existing, err := os.Lstat(databasePath); err == nil {
		if existing.Mode()&os.ModeSymlink != 0 || !existing.Mode().IsRegular() {
			return nil, errors.New("database path must be a regular file, not a symlink")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect database file: %w", err)
	}

	file, err := os.OpenFile(databasePath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("create database file: %w", err)
	}
	info, statErr := file.Stat()
	pathInfo, pathErr := os.Lstat(databasePath)
	if statErr != nil || pathErr != nil || !info.Mode().IsRegular() ||
		pathInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(info, pathInfo) {
		_ = file.Close()
		return nil, errors.New("database file changed during secure open")
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("secure database file permissions: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close database file: %w", err)
	}

	u := url.URL{Scheme: "file", Path: databasePath}
	query := url.Values{}
	query.Set("_busy_timeout", "5000")
	query.Set("_foreign_keys", "on")
	query.Set("_journal_mode", "WAL")
	query.Set("_synchronous", "FULL")
	u.RawQuery = query.Encode()

	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect to SQLite database: %w", err)
	}
	return db, nil
}
