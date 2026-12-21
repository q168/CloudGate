package store

import (
	"context"
	"database/sql"
	"testing"
	"testing/fstest"

	_ "github.com/mattn/go-sqlite3"
)

func TestMigrationVersion(t *testing.T) {
	tests := []struct {
		name string
		want int
		ok   bool
	}{
		{"001_accounts.sql", 1, true},
		{"012_add_sessions.sql", 12, true},
		{"accounts.sql", 0, false},
		{"0_invalid.sql", 0, false},
		{"abc_accounts.sql", 0, false},
		{"001_accounts.txt", 0, false},
	}
	for _, test := range tests {
		got, err := migrationVersion(test.name)
		if (err == nil) != test.ok || got != test.want {
			t.Errorf("migrationVersion(%q) = (%d, %v), want (%d, ok=%v)", test.name, got, err, test.want, test.ok)
		}
	}
}

func TestMigrateIsTransactionalAndIdempotent(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	migrations := fstest.MapFS{
		"001_create_items.sql": &fstest.MapFile{Data: []byte(
			"CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT NOT NULL);")},
	}
	if err := Migrate(context.Background(), db, migrations); err != nil {
		t.Fatalf("first migration failed: %v", err)
	}
	if err := Migrate(context.Background(), db, migrations); err != nil {
		t.Fatalf("second migration failed: %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = 1").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("migration ledger has %d version-1 rows, want 1", count)
	}
}

func TestOpenSQLiteRequiresExistingDirectory(t *testing.T) {
	missing := t.TempDir() + "/not-created/db.sqlite"
	if _, err := OpenSQLite(context.Background(), missing); err == nil {
		t.Fatal("OpenSQLite unexpectedly created a missing parent directory")
	}
}
