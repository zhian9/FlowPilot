package user

import (
	"strings"
	"testing"
)

func TestHashAndVerifyPassword(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		password string
	}{
		{name: "simple", password: "secret123"},
		{name: "boundary 8", password: "12345678"},
		{name: "long ascii", password: strings.Repeat("a", 64)},
		{name: "unicode", password: "密码密码密码密码"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			hash, err := HashPassword(tt.password)
			if err != nil {
				t.Fatalf("HashPassword() error = %v", err)
			}
			if hash == tt.password || strings.Contains(hash, tt.password) {
				t.Fatalf("hash %q contains plaintext", hash)
			}
			if !VerifyPassword(hash, tt.password) {
				t.Error("VerifyPassword() = false, want true")
			}
			if VerifyPassword(hash, tt.password+"x") {
				t.Error("VerifyPassword(wrong) = true, want false")
			}
			if VerifyPassword("not-a-bcrypt-hash", tt.password) {
				t.Error("VerifyPassword(malformed hash) = true, want false")
			}
		})
	}
}

func TestHashPasswordUsesRandomSalt(t *testing.T) {
	t.Parallel()
	first, err := HashPassword("same-password")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	second, err := HashPassword("same-password")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if first == second {
		t.Fatal("two hashes of the same password are identical; salt is not random")
	}
}
