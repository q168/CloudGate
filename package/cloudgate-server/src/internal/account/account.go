// Package account contains security-sensitive account primitives shared by
// the HTTP and persistence layers. It deliberately has no HTTP or database
// dependencies so its invariants can be tested independently.
package account

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	phonePattern = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
	ErrInvalidPhone = errors.New("invalid mainland China mobile number")
	ErrInvalidPassword = errors.New("password must be 12-128 UTF-8 bytes")
)

const (
	MinPasswordBytes = 12
	MaxPasswordBytes = 128
	SessionTokenBytes = 32
)

type ConsentKind string

const (
	ConsentWiFi ConsentKind = "wifi_terms"
	ConsentStorage ConsentKind = "storage_terms"
	ConsentPrivacy ConsentKind = "privacy_notice"
)

func (k ConsentKind) Valid() bool {
	switch k {
	case ConsentWiFi, ConsentStorage, ConsentPrivacy:
		return true
	default:
		return false
	}
}

// ValidatePhone validates syntax only. It does not establish ownership of the
// number; CloudGate intentionally does not send SMS verification codes.
func ValidatePhone(phone string) error {
	if !phonePattern.MatchString(phone) {
		return ErrInvalidPhone
	}
	return nil
}

// ValidatePassword enforces a byte-length bound and valid UTF-8. Passwords are
// never trimmed or normalized because doing so changes user-supplied secrets.
func ValidatePassword(password string) error {
	if !utf8.ValidString(password) || len(password) < MinPasswordBytes || len(password) > MaxPasswordBytes {
		return ErrInvalidPassword
	}
	return nil
}

// NewSessionToken returns a URL-safe, cryptographically random bearer token.
// Persist only SessionTokenHash(token), never the raw token.
func NewSessionToken() (string, error) {
	buf := make([]byte, SessionTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// SessionTokenHash returns a fixed-size digest suitable for a database lookup.
// SHA-256 is appropriate here because tokens are uniformly random high-entropy
// secrets; this function must not be reused for passwords.
func SessionTokenHash(token string) [sha256.Size]byte {
	return sha256.Sum256([]byte(token))
}

// ValidateConsent requires all three independent agreement types. Callers
// must additionally persist each agreement's exact version and grant time.
func ValidateConsents(kinds []ConsentKind) error {
	seen := make(map[ConsentKind]bool, len(kinds))
	for _, kind := range kinds {
		if !kind.Valid() {
			return fmt.Errorf("unknown consent kind %q", kind)
		}
		seen[kind] = true
	}
	for _, required := range []ConsentKind{ConsentWiFi, ConsentStorage, ConsentPrivacy} {
		if !seen[required] {
			return fmt.Errorf("missing required consent %q", required)
		}
	}
	return nil
}

// NormalizePhone is intentionally not provided: identifiers are accepted
// only in the documented canonical 11-digit format.
var _ = strings.TrimSpace
