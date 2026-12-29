package user

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// hashCost is bcrypt.DefaultCost; tests in this package may lower it.
var hashCost = bcrypt.DefaultCost

// HashPassword returns the bcrypt hash of plain.
func HashPassword(plain string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), hashCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// VerifyPassword reports whether plain matches the bcrypt hash.
func VerifyPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// dummyPasswordHash is compared against when a login username does not exist
// so that unknown users and wrong passwords take comparable time, removing
// the timing side channel for username enumeration.
var dummyPasswordHash = func() string {
	hash, err := HashPassword("flowpilot-dummy-password")
	if err != nil {
		return ""
	}
	return hash
}()
