package user

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/golang-jwt/jwt/v5"
	goredis "github.com/redis/go-redis/v9"
)

func newTestRedis(t *testing.T) (*miniredis.Miniredis, *goredis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return mr, rdb
}

func newTestTokenManager(t *testing.T) (*TokenManager, *miniredis.Miniredis) {
	t.Helper()
	mr, rdb := newTestRedis(t)
	tm := NewTokenManager("0123456789abcdef0123456789abcdef", 30*time.Minute, 14*24*time.Hour, rdb)
	fixed := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	tm.now = func() time.Time { return fixed }
	return tm, mr
}

func TestTokenManager_IssueAndParseAccess(t *testing.T) {
	t.Parallel()
	tm, _ := newTestTokenManager(t)

	access, refresh, err := tm.IssuePair(t.Context(), 42)
	if err != nil {
		t.Fatalf("IssuePair() error = %v", err)
	}
	if refresh == "" || access == "" {
		t.Fatal("IssuePair() returned empty tokens")
	}
	userID, err := tm.ParseAccess(access)
	if err != nil {
		t.Fatalf("ParseAccess() error = %v", err)
	}
	if userID != 42 {
		t.Errorf("ParseAccess() userID = %d, want 42", userID)
	}

	// Inspect JWT header and claims without verifying.
	token, _, err := jwt.NewParser().ParseUnverified(access, jwt.MapClaims{})
	if err != nil {
		t.Fatalf("ParseUnverified() error = %v", err)
	}
	if token.Method.Alg() != "HS256" {
		t.Errorf("alg = %q, want HS256", token.Method.Alg())
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatalf("claims type = %T", token.Claims)
	}
	if claims["sub"] != "42" {
		t.Errorf("sub = %v, want 42", claims["sub"])
	}
	if jti, _ := claims["jti"].(string); jti == "" {
		t.Error("jti claim is empty")
	}
	iat, _ := claims["iat"].(float64)
	exp, _ := claims["exp"].(float64)
	if int64(exp-iat) != 1800 {
		t.Errorf("exp-iat = %v, want 1800s", exp-iat)
	}
	if claims["iss"] != jwtIssuer {
		t.Errorf("iss = %v, want %s", claims["iss"], jwtIssuer)
	}
}

func TestTokenManager_RefreshTokenStoredHashed(t *testing.T) {
	t.Parallel()
	tm, mr := newTestTokenManager(t)

	_, refresh, err := tm.IssuePair(t.Context(), 7)
	if err != nil {
		t.Fatalf("IssuePair() error = %v", err)
	}
	keys := mr.Keys()
	if len(keys) != 1 {
		t.Fatalf("redis keys = %v, want 1 key", keys)
	}
	sum := sha256.Sum256([]byte(refresh))
	wantKey := "auth:refresh:" + hex.EncodeToString(sum[:])
	if keys[0] != wantKey {
		t.Errorf("redis key = %q, want %q", keys[0], wantKey)
	}
	if strings.Contains(strings.Join(keys, ","), refresh) {
		t.Error("redis key contains plaintext refresh token")
	}
	if val, err := mr.Get(wantKey); err != nil || val != "7" {
		t.Errorf("redis value = %q, err = %v, want 7", val, err)
	}
	if ttl := mr.TTL(wantKey); ttl != 14*24*time.Hour {
		t.Errorf("ttl = %v, want 336h", ttl)
	}
	if len(refresh) != base64.RawURLEncoding.EncodedLen(32) {
		t.Errorf("refresh token length = %d, want 43", len(refresh))
	}
}

func TestTokenManager_ParseAccessExpired(t *testing.T) {
	t.Parallel()
	tm, _ := newTestTokenManager(t)
	access, _, err := tm.IssuePair(t.Context(), 1)
	if err != nil {
		t.Fatalf("IssuePair() error = %v", err)
	}
	base := tm.now()
	tm.now = func() time.Time { return base.Add(30*time.Minute + time.Second) }
	if _, err := tm.ParseAccess(access); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("ParseAccess(expired) error = %v, want ErrTokenExpired", err)
	}
}

func TestTokenManager_ParseAccessInvalid(t *testing.T) {
	t.Parallel()
	tm, _ := newTestTokenManager(t)
	access, _, err := tm.IssuePair(t.Context(), 1)
	if err != nil {
		t.Fatalf("IssuePair() error = %v", err)
	}

	other := NewTokenManager("another-secret-0123456789abcdef", 30*time.Minute, 14*24*time.Hour, tm.rdb)
	other.now = tm.now
	forged, _, err := other.IssuePair(t.Context(), 1)
	if err != nil {
		t.Fatalf("IssuePair(other) error = %v", err)
	}

	noneToken, err := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
		"iss": jwtIssuer, "sub": "1", "exp": tm.now().Add(time.Hour).Unix(),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none token: %v", err)
	}

	wrongIssuer := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "someone-else", "sub": "1", "exp": tm.now().Add(time.Hour).Unix(),
	})
	wrongIssuerSigned, err := wrongIssuer.SignedString([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("sign wrong-issuer token: %v", err)
	}

	noExp := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": jwtIssuer, "sub": "1"})
	noExpSigned, err := noExp.SignedString([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("sign no-exp token: %v", err)
	}

	tampered := tamperSignature(t, access)

	tests := []struct {
		name  string
		token string
	}{
		{name: "empty", token: ""},
		{name: "garbage", token: "not.a.jwt"},
		{name: "tampered", token: tampered},
		{name: "wrong secret", token: forged},
		{name: "alg none", token: noneToken},
		{name: "wrong issuer", token: wrongIssuerSigned},
		{name: "missing exp", token: noExpSigned},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := tm.ParseAccess(tt.token); !errors.Is(err, ErrTokenInvalid) {
				t.Errorf("ParseAccess() error = %v, want ErrTokenInvalid", err)
			}
		})
	}
}

func tamperSignature(t *testing.T, token string) string {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d parts, want 3", len(parts))
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) == 0 {
		t.Fatalf("decode signature: %v", err)
	}
	sig[0] ^= 0xff
	parts[2] = base64.RawURLEncoding.EncodeToString(sig)
	return strings.Join(parts, ".")
}

func TestTokenManager_ConsumeRefreshOnce(t *testing.T) {
	t.Parallel()
	tm, mr := newTestTokenManager(t)
	_, refresh, err := tm.IssuePair(t.Context(), 55)
	if err != nil {
		t.Fatalf("IssuePair() error = %v", err)
	}
	userID, err := tm.ConsumeRefresh(t.Context(), refresh)
	if err != nil {
		t.Fatalf("ConsumeRefresh() error = %v", err)
	}
	if userID != 55 {
		t.Errorf("userID = %d, want 55", userID)
	}
	if len(mr.Keys()) != 0 {
		t.Errorf("keys after consume = %v, want none", mr.Keys())
	}
	if _, err := tm.ConsumeRefresh(t.Context(), refresh); !errors.Is(err, ErrTokenInvalid) {
		t.Errorf("second ConsumeRefresh() error = %v, want ErrTokenInvalid", err)
	}
	if _, err := tm.ConsumeRefresh(t.Context(), ""); !errors.Is(err, ErrTokenInvalid) {
		t.Errorf("ConsumeRefresh(empty) error = %v, want ErrTokenInvalid", err)
	}
}

func TestTokenManager_Revoke(t *testing.T) {
	t.Parallel()
	tm, _ := newTestTokenManager(t)
	_, refresh, err := tm.IssuePair(t.Context(), 9)
	if err != nil {
		t.Fatalf("IssuePair() error = %v", err)
	}
	// Another user cannot revoke it.
	if err := tm.Revoke(t.Context(), 10, refresh); err != nil {
		t.Fatalf("Revoke(other user) error = %v", err)
	}
	if _, err := tm.consumeRaw(t.Context(), refresh); err != nil {
		t.Fatalf("token should still exist after foreign revoke: %v", err)
	}
	// The real owner can revoke it.
	if err := tm.Revoke(t.Context(), 9, refresh); err != nil {
		t.Fatalf("Revoke(owner) error = %v", err)
	}
	if _, err := tm.ConsumeRefresh(t.Context(), refresh); !errors.Is(err, ErrTokenInvalid) {
		t.Errorf("ConsumeRefresh(after revoke) error = %v, want ErrTokenInvalid", err)
	}
	if err := tm.Revoke(t.Context(), 9, "unknown-token"); err != nil {
		t.Errorf("Revoke(unknown) error = %v", err)
	}
}

func (m *TokenManager) consumeRaw(ctx context.Context, token string) (string, error) {
	return m.rdb.Get(ctx, refreshKey(token)).Result()
}

func TestTokenManager_IssuePairRandom(t *testing.T) {
	t.Parallel()
	tm, _ := newTestTokenManager(t)
	a1, r1, err := tm.IssuePair(t.Context(), 1)
	if err != nil {
		t.Fatalf("IssuePair() error = %v", err)
	}
	a2, r2, err := tm.IssuePair(t.Context(), 1)
	if err != nil {
		t.Fatalf("IssuePair() error = %v", err)
	}
	if a1 == a2 || r1 == r2 {
		t.Fatal("IssuePair() returned repeated tokens")
	}
}

func TestTokenManager_RedisErrors(t *testing.T) {
	t.Parallel()
	tm, mr := newTestTokenManager(t)
	mr.Close()

	if _, _, err := tm.IssuePair(t.Context(), 1); err == nil {
		t.Error("IssuePair() error = nil, want redis error")
	}
	if _, err := tm.ConsumeRefresh(t.Context(), "some-token"); err == nil || errors.Is(err, ErrTokenInvalid) {
		t.Errorf("ConsumeRefresh() error = %v, want redis error", err)
	}
	if err := tm.Revoke(t.Context(), 1, "some-token"); err == nil {
		t.Error("Revoke() error = nil, want redis error")
	}
}

func TestRefreshKeyIsSHA256(t *testing.T) {
	t.Parallel()
	token := "some-refresh-token"
	sum := sha256.Sum256([]byte(token))
	want := "auth:refresh:" + hex.EncodeToString(sum[:])
	if got := refreshKey(token); got != want {
		t.Errorf("refreshKey() = %q, want %q", got, want)
	}
}
