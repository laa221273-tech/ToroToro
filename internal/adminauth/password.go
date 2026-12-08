// Package adminauth validates administrator credentials and derives password hashes.
package adminauth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	passwordIterations = 600_000
	minPasswordLength  = 12
	MaxPasswordLength  = 1024
	hashPrefix         = "pbkdf2-sha256$600000$"
)

// UnknownPasswordHash gives unknown accounts the same password-checking work.
const UnknownPasswordHash = hashPrefix + "AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

var loginPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._@+-]{2,79}$`)

func NormalizeLogin(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	return value, loginPattern.MatchString(value)
}

func HashPassword(password string) (string, error) {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < minPasswordLength || len(password) > MaxPasswordLength {
		return "", errors.New("password must contain at least 12 characters and at most 1024 bytes")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := derive(password, salt)
	if err != nil {
		return "", err
	}
	encoding := base64.RawStdEncoding
	return hashPrefix + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(key), nil
}

func CheckPassword(password, hash string) bool {
	if len(password) > MaxPasswordLength {
		return false
	}
	encoded, ok := strings.CutPrefix(hash, hashPrefix)
	saltString, keyString, split := strings.Cut(encoded, "$")
	if !ok || !split {
		return false
	}
	encoding := base64.RawStdEncoding
	salt, saltErr := encoding.DecodeString(saltString)
	expected, keyErr := encoding.DecodeString(keyString)
	if saltErr != nil || keyErr != nil || len(salt) != 16 || len(expected) != sha256.Size {
		return false
	}
	actual, err := derive(password, salt)
	return err == nil && subtle.ConstantTimeCompare(actual, expected) == 1
}

func derive(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, passwordIterations, sha256.Size)
}
