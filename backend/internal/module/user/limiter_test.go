package user

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

func newTestLimiter(t *testing.T, maxAttempts int, window time.Duration) (*LoginLimiter, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return NewLoginLimiter(rdb, maxAttempts, window), mr
}

func TestLoginLimiter(t *testing.T) {
	t.Parallel()
	limiter, mr := newTestLimiter(t, 3, 5*time.Minute)

	blocked, err := limiter.Blocked(t.Context(), "alice")
	if err != nil || blocked {
		t.Fatalf("Blocked(initial) = %v, %v; want false, nil", blocked, err)
	}

	for i := 1; i <= 2; i++ {
		if err := limiter.RecordFailure(t.Context(), "alice"); err != nil {
			t.Fatalf("RecordFailure() error = %v", err)
		}
		blocked, err := limiter.Blocked(t.Context(), "alice")
		if err != nil || blocked {
			t.Fatalf("Blocked after %d failures = %v, %v; want false", i, blocked, err)
		}
	}
	if err := limiter.RecordFailure(t.Context(), "alice"); err != nil {
		t.Fatalf("RecordFailure(3) error = %v", err)
	}
	blocked, err = limiter.Blocked(t.Context(), "alice")
	if err != nil || !blocked {
		t.Fatalf("Blocked after 3 failures = %v, %v; want true", blocked, err)
	}

	// Keys are case-insensitive so attackers cannot bypass by changing case.
	blocked, err = limiter.Blocked(t.Context(), "ALICE")
	if err != nil || !blocked {
		t.Fatalf("Blocked(ALICE) = %v, %v; want true", blocked, err)
	}

	if ttl := mr.TTL("auth:login_fail:alice"); ttl != 5*time.Minute {
		t.Errorf("ttl = %v, want 5m", ttl)
	}

	// Window expiry lifts the block.
	mr.FastForward(5*time.Minute + time.Second)
	blocked, err = limiter.Blocked(t.Context(), "alice")
	if err != nil || blocked {
		t.Fatalf("Blocked(after window) = %v, %v; want false", blocked, err)
	}
}

func TestLoginLimiter_RedisErrors(t *testing.T) {
	t.Parallel()
	limiter, mr := newTestLimiter(t, 2, 5*time.Minute)
	mr.Close()

	if _, err := limiter.Blocked(t.Context(), "alice"); err == nil {
		t.Error("Blocked() error = nil, want redis error")
	}
	if err := limiter.RecordFailure(t.Context(), "alice"); err == nil {
		t.Error("RecordFailure() error = nil, want redis error")
	}
	if err := limiter.Reset(t.Context(), "alice"); err == nil {
		t.Error("Reset() error = nil, want redis error")
	}
}

func TestLoginLimiter_Reset(t *testing.T) {
	t.Parallel()
	limiter, _ := newTestLimiter(t, 2, 5*time.Minute)

	for i := 0; i < 2; i++ {
		if err := limiter.RecordFailure(t.Context(), "bob"); err != nil {
			t.Fatalf("RecordFailure() error = %v", err)
		}
	}
	if blocked, _ := limiter.Blocked(t.Context(), "bob"); !blocked {
		t.Fatal("Blocked() = false, want true before reset")
	}
	if err := limiter.Reset(t.Context(), "BOB"); err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if blocked, _ := limiter.Blocked(t.Context(), "bob"); blocked {
		t.Fatal("Blocked() = true, want false after reset")
	}
}
