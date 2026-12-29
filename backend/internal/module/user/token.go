package user

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	goredis "github.com/redis/go-redis/v9"
)

const (
	jwtIssuer         = "flowpilot"
	refreshKeyPrefix  = "auth:refresh:"
	refreshTokenBytes = 32
	jtiBytes          = 16
)

var (
	// ErrTokenInvalid is returned for malformed, forged or already-consumed tokens.
	ErrTokenInvalid = errors.New("token invalid")
	// ErrTokenExpired is returned when an access token has expired.
	ErrTokenExpired = errors.New("token expired")
)

// TokenManager signs JWT access tokens and stores rotating opaque refresh
// tokens in Redis. Refresh tokens are never stored in plaintext: the Redis
// key is auth:refresh:{sha256(token)} and the value is the user ID.
type TokenManager struct {
	secret     []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
	rdb        *goredis.Client
	now        func() time.Time
}

// NewTokenManager creates a TokenManager.
func NewTokenManager(secret string, accessTTL, refreshTTL time.Duration, rdb *goredis.Client) *TokenManager {
	return &TokenManager{
		secret:     []byte(secret),
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
		rdb:        rdb,
		now:        time.Now,
	}
}

// AccessTokenTTL returns the configured access token lifetime.
func (m *TokenManager) AccessTokenTTL() time.Duration { return m.accessTTL }

type accessClaims struct {
	jwt.RegisteredClaims
}

// IssuePair creates a new access token and a new refresh token for userID.
func (m *TokenManager) IssuePair(ctx context.Context, userID int64) (accessToken, refreshToken string, err error) {
	accessToken, err = m.signAccess(userID)
	if err != nil {
		return "", "", err
	}
	refreshToken, err = randomToken(refreshTokenBytes)
	if err != nil {
		return "", "", fmt.Errorf("generate refresh token: %w", err)
	}
	if err := m.rdb.Set(ctx, refreshKey(refreshToken), strconv.FormatInt(userID, 10), m.refreshTTL).Err(); err != nil {
		return "", "", fmt.Errorf("store refresh token: %w", err)
	}
	return accessToken, refreshToken, nil
}

func (m *TokenManager) signAccess(userID int64) (string, error) {
	jti, err := randomToken(jtiBytes)
	if err != nil {
		return "", fmt.Errorf("generate jti: %w", err)
	}
	now := m.now().UTC()
	claims := accessClaims{RegisteredClaims: jwt.RegisteredClaims{
		Issuer:    jwtIssuer,
		Subject:   strconv.FormatInt(userID, 10),
		ExpiresAt: jwt.NewNumericDate(now.Add(m.accessTTL)),
		IssuedAt:  jwt.NewNumericDate(now),
		ID:        jti,
	}}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("sign access token: %w", err)
	}
	return signed, nil
}

// ParseAccess validates an access token and returns its user ID.
// It returns ErrTokenExpired for expired tokens and ErrTokenInvalid for
// anything else (bad signature, wrong algorithm/issuer, malformed claims).
func (m *TokenManager) ParseAccess(tokenString string) (int64, error) {
	claims := &accessClaims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuer(jwtIssuer),
		jwt.WithTimeFunc(m.now),
	)
	token, err := parser.ParseWithClaims(tokenString, claims, func(*jwt.Token) (any, error) {
		return m.secret, nil
	})
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return 0, ErrTokenExpired
		}
		return 0, ErrTokenInvalid
	}
	if token == nil || !token.Valid {
		return 0, ErrTokenInvalid
	}
	userID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || userID <= 0 {
		return 0, ErrTokenInvalid
	}
	return userID, nil
}

// ConsumeRefresh atomically consumes (GETDEL) a refresh token and returns its
// owner. A token can be consumed at most once; replays return ErrTokenInvalid.
func (m *TokenManager) ConsumeRefresh(ctx context.Context, token string) (int64, error) {
	if token == "" {
		return 0, ErrTokenInvalid
	}
	val, err := m.rdb.GetDel(ctx, refreshKey(token)).Result()
	if errors.Is(err, goredis.Nil) {
		return 0, ErrTokenInvalid
	}
	if err != nil {
		return 0, fmt.Errorf("consume refresh token: %w", err)
	}
	userID, err := strconv.ParseInt(val, 10, 64)
	if err != nil || userID <= 0 {
		return 0, ErrTokenInvalid
	}
	return userID, nil
}

// Revoke deletes token only when it belongs to userID. Revoking an unknown
// token or a token owned by someone else is a no-op.
func (m *TokenManager) Revoke(ctx context.Context, userID int64, token string) error {
	key := refreshKey(token)
	val, err := m.rdb.Get(ctx, key).Result()
	if errors.Is(err, goredis.Nil) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read refresh token: %w", err)
	}
	if val != strconv.FormatInt(userID, 10) {
		return nil
	}
	if err := m.rdb.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("delete refresh token: %w", err)
	}
	return nil
}

func refreshKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return refreshKeyPrefix + hex.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
