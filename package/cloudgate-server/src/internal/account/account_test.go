package account

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestValidatePhone(t *testing.T) {
	valid := []string{"13800138000", "19912345678"}
	for _, value := range valid {
		if err := ValidatePhone(value); err != nil {
			t.Errorf("ValidatePhone(%q): %v", value, err)
		}
	}
	invalid := []string{"", "12800138000", "1380013800", "138001380000", "+8613800138000", "138 0013 8000", "abcdefghijk"}
	for _, value := range invalid {
		if err := ValidatePhone(value); err == nil {
			t.Errorf("ValidatePhone(%q) unexpectedly succeeded", value)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	valid := []string{"123456789012", strings.Repeat("a", MaxPasswordBytes), "长密码测试用例abc123"}
	for _, value := range valid {
		if err := ValidatePassword(value); err != nil {
			t.Errorf("ValidatePassword(%q): %v", value, err)
		}
	}
	invalid := []string{"short", "12345678901", strings.Repeat("a", MaxPasswordBytes+1), string([]byte{0xff, 0xfe, 0xfd, 0xfc, 0xfb, 0xfa, 0xf9, 0xf8, 0xf7, 0xf6, 0xf5, 0xf4})}
	for _, value := range invalid {
		if err := ValidatePassword(value); err == nil {
			t.Errorf("ValidatePassword(%q) unexpectedly succeeded", value)
		}
	}
}

func TestSessionToken(t *testing.T) {
	first, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(first)
	if err != nil {
		t.Fatalf("token is not URL-safe base64: %v", err)
	}
	if len(raw) != SessionTokenBytes {
		t.Fatalf("token has %d random bytes, want %d", len(raw), SessionTokenBytes)
	}
	if first == second {
		t.Fatal("two generated session tokens unexpectedly match")
	}
	if SessionTokenHash(first) == SessionTokenHash(second) {
		t.Fatal("different tokens unexpectedly have the same digest")
	}
}

func TestValidateConsents(t *testing.T) {
	all := []ConsentKind{ConsentWiFi, ConsentStorage, ConsentPrivacy}
	if err := ValidateConsents(all); err != nil {
		t.Fatalf("all consents rejected: %v", err)
	}
	if err := ValidateConsents([]ConsentKind{ConsentWiFi, ConsentPrivacy}); err == nil {
		t.Fatal("missing storage consent was accepted")
	}
	if err := ValidateConsents(append(all, ConsentKind("marketing"))); err == nil {
		t.Fatal("unknown consent was accepted")
	}
}

func TestNewUserID(t *testing.T) {
	first, err := NewUserID()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewUserID()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 36 || first[8] != '-' || first[13] != '-' || first[18] != '-' || first[23] != '-' {
		t.Fatalf("invalid UUID layout: %q", first)
	}
	if first[14] != '4' {
		t.Fatalf("UUID version = %q, want 4", first[14])
	}
	if first[19] != '8' && first[19] != '9' && first[19] != 'a' && first[19] != 'b' {
		t.Fatalf("UUID variant nibble = %q, want RFC 4122 variant", first[19])
	}
	if first == second {
		t.Fatal("generated duplicate user UUID")
	}
}
