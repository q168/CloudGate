package account

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonTime       uint32 = 2
	argonMemoryKiB  uint32 = 32 * 1024
	argonThreads    uint8  = 1
	argonKeyBytes   uint32 = 32
	argonSaltBytes         = 16
)

var ErrPasswordMismatch = errors.New("password mismatch")

// HashPassword creates a PHC-style Argon2id v=19 string. The initial settings
// use 32 MiB, two passes and one lane to limit peak RAM on embedded routers.
// Benchmark on the target hardware before changing these parameters.
func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	salt := make([]byte, argonSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyBytes)
	encoded := fmt.Sprintf("argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemoryKiB, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key))
	return encoded, nil
}

// VerifyPassword checks an encoded Argon2id hash. It strictly bounds encoded
// parameters before running the KDF so a corrupted database row cannot request
// unbounded memory or CPU. It never accepts another algorithm or version.
func VerifyPassword(password, encoded string) error {
	if len(encoded) > 256 {
		return errors.New("password hash exceeds maximum encoded length")
	}
	if err := ValidatePassword(password); err != nil {
		return err
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "argon2id" || parts[1] != "v=19" {
		return errors.New("unsupported password hash format")
	}
	params := strings.Split(parts[2], ",")
	if len(params) != 3 {
		return errors.New("invalid Argon2id parameters")
	}
	values := make(map[string]uint64, 3)
	for _, item := range params {
		pair := strings.SplitN(item, "=", 2)
		if len(pair) != 2 {
			return errors.New("invalid Argon2id parameter")
		}
		value, err := strconv.ParseUint(pair[1], 10, 32)
		if err != nil {
			return errors.New("invalid Argon2id parameter")
		}
		if _, exists := values[pair[0]]; exists {
			return errors.New("duplicate Argon2id parameter")
		}
		values[pair[0]] = value
	}
	memory, mok := values["m"]
	passes, tok := values["t"]
	threads, pok := values["p"]
	if !mok || !tok || !pok || len(values) != 3 ||
		memory < 19*1024 || memory > 64*1024 ||
		passes < 1 || passes > 4 ||
		threads < 1 || threads > 4 {
		return errors.New("Argon2id parameters outside accepted bounds")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(salt) < 16 || len(salt) > 32 {
		return errors.New("invalid Argon2id salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expected) != int(argonKeyBytes) {
		return errors.New("invalid Argon2id digest")
	}
	actual := argon2.IDKey([]byte(password), salt, uint32(passes), uint32(memory), uint8(threads), uint32(len(expected)))
	if subtle.ConstantTimeCompare(actual, expected) != 1 {
		return ErrPasswordMismatch
	}
	return nil
}
