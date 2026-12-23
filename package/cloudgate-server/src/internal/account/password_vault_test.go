package account

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPasswordVaultRoundTripAndCiphertextDoesNotContainPlaintext(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	vault, err := NewPasswordVault(key)
	if err != nil {
		t.Fatal(err)
	}
	password := "local-private-password"
	encrypted, err := vault.Encrypt(password)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encrypted, []byte(password)) {
		t.Fatal("ciphertext contains plaintext")
	}
	plain, err := vault.Decrypt(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	if plain != password {
		t.Fatalf("decrypted password mismatch: %q", plain)
	}
	other, err := NewPasswordVault(bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Decrypt(encrypted); err == nil {
		t.Fatal("wrong key must not decrypt")
	}
}

func TestLoadOrCreatePasswordVaultKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cloudgate", "password.key")
	first, err := LoadOrCreatePasswordVaultKey(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := LoadOrCreatePasswordVaultKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("key changed across reload")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("key permissions are too broad: %o", info.Mode().Perm())
	}
}
