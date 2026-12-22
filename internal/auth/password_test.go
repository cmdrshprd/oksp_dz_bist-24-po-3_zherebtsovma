package auth

import (
	"strings"
	"testing"
)

func TestHashAndVerifyPassword_ValidAndInvalid(t *testing.T) {
	hash := HashPassword("demo123", "fixed-salt")
	parts := strings.Split(hash, ":")
	if len(parts) != 2 || len(parts[1]) != 64 {
		t.Fatalf("unexpected hash format: %q", hash)
	}
	if !VerifyPassword(hash, "demo123") {
		t.Fatal("expected valid password to verify")
	}
	if VerifyPassword(hash, "wrong") {
		t.Fatal("expected wrong password to fail verification")
	}
}

func TestVerifyPassword_MalformedStoredHash(t *testing.T) {
	cases := []string{"", "nocolon", ":deadbeef", "zz:deadbeef", "6162:short", "6162:aa:bb"}
	for _, tc := range cases {
		if VerifyPassword(tc, "demo123") {
			t.Fatalf("expected malformed hash %q to return false", tc)
		}
	}
}
