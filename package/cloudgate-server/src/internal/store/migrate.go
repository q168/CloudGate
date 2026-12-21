// Package store owns persistent database initialization and schema migration.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

// Migrate applies numbered SQL migrations from migrationsFS in ascending
// order. The caller must open the database only after the persistent storage
// mount has been verified. A single connection keeps SQLite PRAGMA settings
// scoped consistently while migration transactions execute.
func Migrate(ctx context.Context, db *sql.DB, migrationsFS fs.FS) error {
	if db == nil {
		return errors.New("database is nil")
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		return fmt.Errorf("enable SQLite foreign keys: %w", err)
	}
	entries, err := fs.ReadDir(migrationsFS, ".")
	if err != nil {
		return fmt.Errorf("read migration directory: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	if len(names) == 0 {
		return errors.New("no database migrations found")
	}

	for _, name := range names {
		version, err := migrationVersion(name)
		if err != nil {
			return err
		}
		script, err := fs.ReadFile(migrationsFS, path.Clean(name))
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at INTEGER NOT NULL
		)`); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("initialize migration ledger: %w", err)
		}
		var present int
		err = tx.QueryRowContext(ctx, "SELECT 1 FROM schema_migrations WHERE version = ?", version).Scan(&present)
		if err == nil {
			if rollbackErr := tx.Rollback(); rollbackErr != nil {
				return fmt.Errorf("close skipped migration %s: %w", name, rollbackErr)
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			_ = tx.Rollback()
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if _, err = tx.ExecContext(ctx, string(script)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("execute migration %s: %w", name, err)
		}
		if _, err = tx.ExecContext(ctx,
			"INSERT INTO schema_migrations(version, applied_at) VALUES (?, unixepoch())", version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err = tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}

func migrationVersion(name string) (int, error) {
	if !strings.HasSuffix(name, ".sql") {
		return 0, fmt.Errorf("invalid migration filename %q", name)
	}
	separator := strings.IndexByte(name, '_')
	if separator < 1 {
		return 0, fmt.Errorf("migration filename must start with a numeric version: %q", name)
	}
	version, err := strconv.Atoi(name[:separator])
	if err != nil || version < 1 {
		return 0, fmt.Errorf("invalid migration version in %q", name)
	}
	return version, nil
}
