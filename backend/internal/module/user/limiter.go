package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

const loginFailKeyPrefix = "auth:login_fail:"

// LoginLimiter counts consecutive failed logins per username in Redis.
type LoginLimiter struct {
	rdb         *goredis.Client
	maxAttempts int
	window      time.Duration
}

// NewLoginLimiter creates a LoginLimiter.
func NewLoginLimiter(rdb *goredis.Client, maxAttempts int, window time.Duration) *LoginLimiter {
	return &LoginLimiter{rdb: rdb, maxAttempts: maxAttempts, window: window}
}

func (l *LoginLimiter) key(username string) string {
	// Usernames are matched case-insensitively by MySQL's collation, so the
	// limiter key must be case-insensitive too to prevent bypass.
	return loginFailKeyPrefix + strings.ToLower(username)
}

// Blocked reports whether the username has reached the failure limit.
func (l *LoginLimiter) Blocked(ctx context.Context, username string) (bool, error) {
	n, err := l.rdb.Get(ctx, l.key(username)).Int()
	if errors.Is(err, goredis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read login failures: %w", err)
	}
	return n >= l.maxAttempts, nil
}

// RecordFailure increments the consecutive failure counter and refreshes the
// window.
func (l *LoginLimiter) RecordFailure(ctx context.Context, username string) error {
	key := l.key(username)
	pipe := l.rdb.TxPipeline()
	pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, l.window)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	return nil
}

// Reset clears the failure counter after a successful login.
func (l *LoginLimiter) Reset(ctx context.Context, username string) error {
	if err := l.rdb.Del(ctx, l.key(username)).Err(); err != nil {
		return fmt.Errorf("reset login failures: %w", err)
	}
	return nil
}
