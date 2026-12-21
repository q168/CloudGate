package store

import "testing"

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
