package main

import (
	"context"
	"database/sql"
	"testing"

	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

func TestEmbeddedAccountMigrations(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	migrations, err := embeddedMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(context.Background(), db, migrations); err != nil {
		t.Fatalf("apply embedded account migrations: %v", err)
	}
	for _, table := range []string{"accounts", "sessions", "consent_records", "account_roles", "security_audit", "schema_migrations"} {
		var found string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&found)
		if err != nil {
			t.Errorf("expected table %q: %v", table, err)
		}
	}
	var passwordCiphertextColumn int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='password_ciphertext'").Scan(&passwordCiphertextColumn); err != nil {
		t.Fatal(err)
	}
	if passwordCiphertextColumn != 1 {
		t.Fatal("accounts.password_ciphertext column missing")
	}
	if err := store.Migrate(context.Background(), db, migrations); err != nil {
		t.Fatalf("reapply embedded migrations: %v", err)
	}
}
