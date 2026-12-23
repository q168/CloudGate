package account

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type PasswordVault struct{ aead cipher.AEAD }

func NewPasswordVault(key []byte) (*PasswordVault, error) {
	if len(key) != 32 {
		return nil, errors.New("password vault key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("initialize password vault cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("initialize password vault AEAD: %w", err)
	}
	return &PasswordVault{aead: aead}, nil
}

func (v *PasswordVault) Encrypt(password string) ([]byte, error) {
	if v == nil || v.aead == nil {
		return nil, errors.New("password vault is unavailable")
	}
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return v.aead.Seal(nonce, nonce, []byte(password), []byte("cloudgate-user-password-v1")), nil
}

func (v *PasswordVault) Decrypt(ciphertext []byte) (string, error) {
	if v == nil || v.aead == nil {
		return "", errors.New("password vault is unavailable")
	}
	if len(ciphertext) < v.aead.NonceSize()+v.aead.Overhead() {
		return "", errors.New("invalid encrypted password")
	}
	nonce := ciphertext[:v.aead.NonceSize()]
	plain, err := v.aead.Open(nil, nonce, ciphertext[v.aead.NonceSize():], []byte("cloudgate-user-password-v1"))
	if err != nil {
		return "", errors.New("unable to decrypt password")
	}
	return string(plain), nil
}

// LoadOrCreatePasswordVaultKey stores a random key outside the user data disk.
// The key file must be a regular file with no group/other permissions.
func LoadOrCreatePasswordVaultKey(path string) ([]byte, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("vault key path must be absolute and clean")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create vault key directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, errors.New("vault key directory must be a real directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, fmt.Errorf("secure vault key directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		key := make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, key); err != nil {
			_ = file.Close()
			_ = os.Remove(path)
			return nil, err
		}
		if _, err := file.Write(key); err != nil {
			_ = file.Close()
			_ = os.Remove(path)
			return nil, err
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			_ = os.Remove(path)
			return nil, err
		}
		if err := file.Close(); err != nil {
			return nil, err
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("create vault key: %w", err)
	}
	info, err = os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("vault key must be a private regular file")
	}
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read vault key: %w", err)
	}
	if len(key) != 32 {
		return nil, errors.New("vault key file must contain exactly 32 bytes")
	}
	return key, nil
}

func EncodeVaultKey(key []byte) string { return base64.RawStdEncoding.EncodeToString(key) }
