package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

// HashPassword computes a salted SHA-256 hash encoded as "<salt_hex>:<sha256_hex>".
func HashPassword(password, salt string) string {
	saltHex := hex.EncodeToString([]byte(salt))
	sum := sha256.Sum256([]byte(salt + ":" + password))
	return saltHex + ":" + hex.EncodeToString(sum[:])
}

// VerifyPassword verifies a plaintext password against a stored "<salt_hex>:<sha256_hex>" hash.
func VerifyPassword(storedHash, password string) bool {
	parts := strings.Split(storedHash, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}

	saltBytes, err := hex.DecodeString(parts[0])
	if err != nil {
		return false
	}

	hashBytes, err := hex.DecodeString(parts[1])
	if err != nil || len(hashBytes) != sha256.Size {
		return false
	}

	expected := sha256.Sum256([]byte(string(saltBytes) + ":" + password))
	return subtle.ConstantTimeCompare(hashBytes, expected[:]) == 1
}
