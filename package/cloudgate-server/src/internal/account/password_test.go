package account

import (
	"errors"
	"strings"
	"testing"
)

func TestArgon2idPasswordRoundTrip(t *testing.T) {
	password := "a-correct-password-for-cloudgate"
	encoded, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encoded, "argon2id$v=19$") {
		t.Fatalf("unexpected encoded hash format: %q", encoded)
	}
	if err := VerifyPassword(password, encoded); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
	if err := VerifyPassword(password+"x", encoded); !errors.Is(err, ErrPasswordMismatch) {
		t.Fatalf("wrong password error = %v, want ErrPasswordMismatch", err)
	}
	other, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if encoded == other {
		t.Fatal("hashes with independently generated salts unexpectedly match")
	}
}

func TestVerifyPasswordRejectsUnsafeHashParameters(t *testing.T) {
	cases := []string{
		"argon2i$v=19$m=32768,t=2,p=1$YWJjZGVmZ2hpamtsbW5vcA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"argon2id$v=16$m=32768,t=2,p=1$YWJjZGVmZ2hpamtsbW5vcA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"argon2id$v=19$m=999999999,t=2,p=1$YWJjZGVmZ2hpamtsbW5vcA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"argon2id$v=19$m=32768,t=2,p=1,p=1$YWJjZGVmZ2hpamtsbW5vcA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"argon2id$v=19$m=32768,t=2,p=1$bad!salt$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		strings.Repeat("x", 257),
	}
	for _, encoded := range cases {
		if err := VerifyPassword("a-correct-password", encoded); err == nil {
			t.Errorf("unsafe hash accepted: %s", encoded)
		}
	}
}
