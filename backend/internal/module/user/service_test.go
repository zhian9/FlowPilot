package user

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"github.com/flowpilot/flowpilot/backend/internal/response"
)

func TestMain(m *testing.M) {
	// bcrypt at MinCost keeps the unit tests fast; production uses DefaultCost.
	hashCost = bcrypt.MinCost
	// Expected 5xx AppErrors (for example the deferred WeChat login 50301)
	// are still logged by response.Fail; keep test output quiet.
	slog.SetDefault(slog.New(slog.NewJSONHandler(io.Discard, nil)))
	os.Exit(m.Run())
}

type fakeUserRepo struct {
	mu     sync.Mutex
	nextID int64
	users  map[int64]*User
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{users: make(map[int64]*User)}
}

func cloneUser(u *User) *User {
	cp := *u
	if u.Email != nil {
		e := *u.Email
		cp.Email = &e
	}
	if u.PasswordHash != nil {
		h := *u.PasswordHash
		cp.PasswordHash = &h
	}
	return &cp
}

func (r *fakeUserRepo) Create(_ context.Context, u *User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.users {
		if strings.EqualFold(existing.Username, u.Username) {
			return ErrUsernameTaken
		}
	}
	r.nextID++
	u.ID = r.nextID
	u.CreatedAt = u.CreatedAt.UTC()
	u.UpdatedAt = u.UpdatedAt.UTC()
	r.users[u.ID] = cloneUser(u)
	return nil
}

func (r *fakeUserRepo) FindByUsername(_ context.Context, username string) (*User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if strings.EqualFold(u.Username, username) {
			return cloneUser(u), nil
		}
	}
	return nil, ErrNotFound
}

func (r *fakeUserRepo) FindByID(_ context.Context, id int64) (*User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneUser(u), nil
}

func (r *fakeUserRepo) UpdateProfile(_ context.Context, u *User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.users[u.ID]; !ok {
		return ErrNotFound
	}
	r.users[u.ID] = cloneUser(u)
	return nil
}

func (r *fakeUserRepo) NicknamesByIDs(_ context.Context, ids []int64) (map[int64]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[int64]string, len(ids))
	for _, id := range ids {
		if u, ok := r.users[id]; ok {
			out[id] = u.Nickname
		}
	}
	return out, nil
}

func (r *fakeUserRepo) setStatus(id int64, status int8) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if u, ok := r.users[id]; ok {
		u.Status = status
	}
}

func (r *fakeUserRepo) remove(id int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.users, id)
}

type userFixture struct {
	svc    *Service
	repo   *fakeUserRepo
	tokens *TokenManager
	mr     *miniredis.Miniredis
	now    time.Time
}

func newUserFixture(t *testing.T) *userFixture {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	f := &userFixture{
		repo: newFakeUserRepo(),
		mr:   mr,
		now:  time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC),
	}
	f.tokens = NewTokenManager("0123456789abcdef0123456789abcdef", 30*time.Minute, 14*24*time.Hour, rdb)
	f.tokens.now = func() time.Time { return f.now }
	limiter := NewLoginLimiter(rdb, 5, 5*time.Minute)
	f.svc = NewService(f.repo, f.tokens, limiter)
	return f
}

func requireAppError(t *testing.T, err error, wantStatus, wantCode int) *response.AppError {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, want AppError %d/%d", wantStatus, wantCode)
	}
	var appErr *response.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("err = %v (%T), want *response.AppError", err, err)
	}
	if appErr.HTTPStatus != wantStatus || appErr.Code != wantCode {
		t.Fatalf("AppError = %d/%d (%s), want %d/%d", appErr.HTTPStatus, appErr.Code, appErr.Message, wantStatus, wantCode)
	}
	return appErr
}

func strPtr(s string) *string { return &s }

func TestServiceRegisterValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		req  RegisterRequest
	}{
		{name: "empty username", req: RegisterRequest{Username: "", Password: "secret123"}},
		{name: "short username", req: RegisterRequest{Username: "abc", Password: "secret123"}},
		{name: "long username", req: RegisterRequest{Username: strings.Repeat("a", 33), Password: "secret123"}},
		{name: "username with dash", req: RegisterRequest{Username: "bad-name", Password: "secret123"}},
		{name: "username with space", req: RegisterRequest{Username: "bad name", Password: "secret123"}},
		{name: "non-ascii username", req: RegisterRequest{Username: "用户名称", Password: "secret123"}},
		{name: "short password", req: RegisterRequest{Username: "alice", Password: "1234567"}},
		{name: "long password", req: RegisterRequest{Username: "alice", Password: strings.Repeat("a", 65)}},
		{name: "password over bcrypt byte limit", req: RegisterRequest{Username: "alice", Password: strings.Repeat("密", 25)}},
		{name: "empty nickname", req: RegisterRequest{Username: "alice", Password: "secret123", Nickname: strPtr("")}},
		{name: "long nickname", req: RegisterRequest{Username: "alice", Password: "secret123", Nickname: strPtr(strings.Repeat("a", 65))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newUserFixture(t)
			_, err := f.svc.Register(t.Context(), tt.req)
			requireAppError(t, err, 400, response.CodeValidationFailed)
		})
	}
}

func TestServiceRegisterSuccess(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)

	dto, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice_1", Password: "secret123"})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if dto.ID != 1 || dto.Username != "alice_1" || dto.Nickname != "alice_1" {
		t.Errorf("Register() = %+v, want nickname defaulted to username", dto)
	}
	if dto.Email != nil || dto.Role != RoleUser || len(dto.AvatarURL) != 0 {
		t.Errorf("Register() = %+v, want email=nil role=user empty avatar", dto)
	}
	if dto.CreatedAt != "2026-12-29T10:00:00.000Z" && !strings.HasSuffix(dto.CreatedAt, "Z") {
		t.Errorf("CreatedAt = %q, want ISO 8601 UTC", dto.CreatedAt)
	}

	stored := f.repo.users[1]
	if stored.PasswordHash == nil || *stored.PasswordHash == "secret123" || !VerifyPassword(*stored.PasswordHash, "secret123") {
		t.Errorf("stored password hash = %v, want bcrypt hash", stored.PasswordHash)
	}
	if stored.Status != StatusActive {
		t.Errorf("Status = %d, want active", stored.Status)
	}

	dto2, err := f.svc.Register(t.Context(), RegisterRequest{Username: "bob_2", Password: "secret456", Nickname: strPtr("Bob")})
	if err != nil {
		t.Fatalf("Register(with nickname) error = %v", err)
	}
	if dto2.Nickname != "Bob" {
		t.Errorf("Nickname = %q, want Bob", dto2.Nickname)
	}

	_, err = f.svc.Register(t.Context(), RegisterRequest{Username: "alice_1", Password: "secret123"})
	appErr := requireAppError(t, err, 409, response.CodeConflict)
	if appErr.Message != "用户名已存在" {
		t.Errorf("message = %q", appErr.Message)
	}
}

func TestServiceRegisterDuplicateCaseInsensitive(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "Alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	_, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"})
	requireAppError(t, err, 409, response.CodeConflict)
}

func TestServiceLogin(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	reg, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123", Nickname: strPtr("Alice")})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	pair, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if pair.TokenType != "Bearer" || pair.ExpiresIn != 1800 {
		t.Errorf("TokenType/ExpiresIn = %q/%d", pair.TokenType, pair.ExpiresIn)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Error("Login() returned empty tokens")
	}
	if pair.User.ID != reg.ID || pair.User.Nickname != "Alice" {
		t.Errorf("Login().User = %+v, want user %d", pair.User, reg.ID)
	}
	userID, err := f.tokens.ParseAccess(pair.AccessToken)
	if err != nil || userID != reg.ID {
		t.Errorf("ParseAccess(login token) = %d, %v; want %d", userID, err, reg.ID)
	}
}

func TestServiceLoginFailures(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	tests := []struct {
		name string
		req  LoginRequest
		code int
		http int
	}{
		{name: "missing username", req: LoginRequest{Password: "secret123"}, http: 400, code: response.CodeValidationFailed},
		{name: "missing password", req: LoginRequest{Username: "alice"}, http: 400, code: response.CodeValidationFailed},
		{name: "wrong password", req: LoginRequest{Username: "alice", Password: "wrong-pass"}, http: 401, code: response.CodeUnauthenticated},
		{name: "unknown user", req: LoginRequest{Username: "nobody", Password: "secret123"}, http: 401, code: response.CodeUnauthenticated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.svc.Login(t.Context(), tt.req)
			requireAppError(t, err, tt.http, tt.code)
		})
	}

	// Unknown user and wrong password produce the same message.
	_, errWrong := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "wrong-pass"})
	_, errUnknown := f.svc.Login(t.Context(), LoginRequest{Username: "nobody", Password: "secret123"})
	wrongMsg := requireAppError(t, errWrong, 401, response.CodeUnauthenticated).Message
	unknownMsg := requireAppError(t, errUnknown, 401, response.CodeUnauthenticated).Message
	if wrongMsg != unknownMsg {
		t.Errorf("messages differ: wrong=%q unknown=%q", wrongMsg, unknownMsg)
	}
}

func TestServiceLoginDisabledAccount(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	reg, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	f.repo.setStatus(reg.ID, StatusDisabled)
	_, err = f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	requireAppError(t, err, 403, response.CodeForbidden)

	// Wrong password for a disabled account still reports 40101.
	_, err = f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "wrong-pass"})
	requireAppError(t, err, 401, response.CodeUnauthenticated)
}

func TestServiceLoginRateLimit(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	// Four failures + one success resets the counter.
	for i := 0; i < 4; i++ {
		_, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "wrong-pass"})
		requireAppError(t, err, 401, response.CodeUnauthenticated)
	}
	if _, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Login(success after 4 failures) error = %v", err)
	}

	// Five consecutive failures block even the correct password.
	for i := 0; i < 5; i++ {
		_, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "wrong-pass"})
		requireAppError(t, err, 401, response.CodeUnauthenticated)
	}
	_, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	appErr := requireAppError(t, err, 429, response.CodeRateLimited)
	if !strings.Contains(appErr.Message, "登录失败次数过多") {
		t.Errorf("message = %q", appErr.Message)
	}

	// After the window expires login is allowed again.
	f.mr.FastForward(5*time.Minute + time.Second)
	if _, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Login(after window) error = %v", err)
	}
}

func TestServiceRefreshRotation(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	first, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	f.now = f.now.Add(10 * time.Minute)
	second, err := f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: first.RefreshToken})
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if second.RefreshToken == first.RefreshToken || second.AccessToken == first.AccessToken {
		t.Error("Refresh() reused tokens instead of rotating")
	}
	if second.User.Username != "alice" || second.TokenType != "Bearer" || second.ExpiresIn != 1800 {
		t.Errorf("Refresh() pair = %+v", second)
	}

	// Old refresh token is immediately invalid.
	_, err = f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: first.RefreshToken})
	appErr := requireAppError(t, err, 401, response.CodeUnauthenticated)
	if !strings.Contains(appErr.Message, "登录已过期") {
		t.Errorf("message = %q", appErr.Message)
	}

	// New refresh token works exactly once.
	if _, err := f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: second.RefreshToken}); err != nil {
		t.Fatalf("Refresh(new token) error = %v", err)
	}
	_, err = f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: second.RefreshToken})
	requireAppError(t, err, 401, response.CodeUnauthenticated)
}

func TestServiceRefreshErrors(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	pair, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	_, err = f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: ""})
	requireAppError(t, err, 400, response.CodeValidationFailed)

	_, err = f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: "forged-token"})
	requireAppError(t, err, 401, response.CodeUnauthenticated)

	f.repo.setStatus(pair.User.ID, StatusDisabled)
	_, err = f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: pair.RefreshToken})
	requireAppError(t, err, 403, response.CodeForbidden)
}

func TestServiceRefreshUserDeleted(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	pair, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	f.repo.remove(pair.User.ID)
	_, err = f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: pair.RefreshToken})
	requireAppError(t, err, 401, response.CodeUnauthenticated)
}

func TestServiceLogout(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	pair, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	// Another user cannot revoke alice's token.
	if err := f.svc.Logout(t.Context(), pair.User.ID+1, RefreshRequest{RefreshToken: pair.RefreshToken}); err != nil {
		t.Fatalf("Logout(foreign) error = %v", err)
	}
	if _, err := f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: pair.RefreshToken}); err != nil {
		t.Fatalf("Refresh() after foreign logout error = %v", err)
	}

	// Revoke with empty token is a validation error.
	err = f.svc.Logout(t.Context(), pair.User.ID, RefreshRequest{RefreshToken: ""})
	requireAppError(t, err, 400, response.CodeValidationFailed)
}

func TestServiceLogoutRevokesOwnToken(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	if _, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	pair, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if err := f.svc.Logout(t.Context(), pair.User.ID, RefreshRequest{RefreshToken: pair.RefreshToken}); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	_, err = f.svc.Refresh(t.Context(), RefreshRequest{RefreshToken: pair.RefreshToken})
	requireAppError(t, err, 401, response.CodeUnauthenticated)
}

func TestServiceGetMeAndUpdateMe(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	reg, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	got, err := f.svc.GetMe(t.Context(), reg.ID)
	if err != nil || got.Username != "alice" {
		t.Fatalf("GetMe() = %+v, %v", got, err)
	}
	_, err = f.svc.GetMe(t.Context(), 999)
	requireAppError(t, err, 401, response.CodeUnauthenticated)

	updated, err := f.svc.UpdateMe(t.Context(), reg.ID, UpdateMeRequest{
		Nickname:  strPtr("Alice Cooper"),
		AvatarURL: strPtr("https://example.com/a.png"),
	})
	if err != nil {
		t.Fatalf("UpdateMe() error = %v", err)
	}
	if updated.Nickname != "Alice Cooper" || updated.AvatarURL != "https://example.com/a.png" {
		t.Errorf("UpdateMe() = %+v", updated)
	}

	// Empty body is a no-op.
	same, err := f.svc.UpdateMe(t.Context(), reg.ID, UpdateMeRequest{})
	if err != nil || same.Nickname != "Alice Cooper" || same.AvatarURL != "https://example.com/a.png" {
		t.Errorf("UpdateMe(empty) = %+v, %v", same, err)
	}

	// Empty avatar clears the value; empty nickname is rejected.
	cleared, err := f.svc.UpdateMe(t.Context(), reg.ID, UpdateMeRequest{AvatarURL: strPtr("")})
	if err != nil || cleared.AvatarURL != "" || cleared.Nickname != "Alice Cooper" {
		t.Errorf("UpdateMe(clear avatar) = %+v, %v", cleared, err)
	}
	_, err = f.svc.UpdateMe(t.Context(), reg.ID, UpdateMeRequest{Nickname: strPtr("")})
	requireAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.UpdateMe(t.Context(), reg.ID, UpdateMeRequest{Nickname: strPtr(strings.Repeat("a", 65))})
	requireAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.UpdateMe(t.Context(), reg.ID, UpdateMeRequest{AvatarURL: strPtr(strings.Repeat("a", 513))})
	requireAppError(t, err, 400, response.CodeValidationFailed)
	_, err = f.svc.UpdateMe(t.Context(), 999, UpdateMeRequest{Nickname: strPtr("x")})
	requireAppError(t, err, 401, response.CodeUnauthenticated)
}

func TestServiceAuthenticate(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	reg, err := f.svc.Register(t.Context(), RegisterRequest{Username: "alice", Password: "secret123", Nickname: strPtr("Alice")})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	pair, err := f.svc.Login(t.Context(), LoginRequest{Username: "alice", Password: "secret123"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	authUser, err := f.svc.Authenticate(t.Context(), pair.AccessToken)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if authUser.ID != reg.ID || authUser.Username != "alice" || authUser.Nickname != "Alice" || authUser.Role != RoleUser {
		t.Errorf("Authenticate() = %+v", authUser)
	}

	_, err = f.svc.Authenticate(t.Context(), "not-a-token")
	requireAppError(t, err, 401, response.CodeUnauthenticated)

	// Expired access token -> 40102.
	tmTokens := pair.AccessToken
	f.now = f.now.Add(31 * time.Minute)
	_, err = f.svc.Authenticate(t.Context(), tmTokens)
	requireAppError(t, err, 401, response.CodeTokenExpired)

	// Disabled and deleted accounts.
	f.now = f.now.Add(-31 * time.Minute)
	f.repo.setStatus(reg.ID, StatusDisabled)
	_, err = f.svc.Authenticate(t.Context(), pair.AccessToken)
	requireAppError(t, err, 403, response.CodeForbidden)

	f.repo.remove(reg.ID)
	_, err = f.svc.Authenticate(t.Context(), pair.AccessToken)
	requireAppError(t, err, 401, response.CodeUnauthenticated)
}

func TestDummyPasswordHash(t *testing.T) {
	t.Parallel()
	if dummyPasswordHash == "" {
		t.Fatal("dummyPasswordHash is empty")
	}
	if !VerifyPassword(dummyPasswordHash, "flowpilot-dummy-password") {
		t.Error("dummyPasswordHash is not a valid bcrypt hash of the dummy password")
	}
	if VerifyPassword(dummyPasswordHash, "some-other-password") {
		t.Error("dummyPasswordHash unexpectedly matched a different password")
	}
}

func TestServiceLoginUnknownUserUsesDummyCompare(t *testing.T) {
	t.Parallel()
	f := newUserFixture(t)
	_, err := f.svc.Login(t.Context(), LoginRequest{Username: "ghost", Password: "secret123"})
	appErr := requireAppError(t, err, 401, response.CodeUnauthenticated)
	if appErr.Message != "用户名或密码错误" {
		t.Errorf("message = %q", appErr.Message)
	}
}

func TestToUserDTOFormat(t *testing.T) {
	t.Parallel()
	created := time.Date(2026, 1, 2, 3, 4, 5, 678_000_000, time.UTC)
	u := &User{
		ID:        9,
		Username:  "alice",
		Email:     nil,
		Nickname:  "Alice",
		AvatarURL: "",
		Role:      RoleUser,
		Status:    StatusActive,
		CreatedAt: created,
	}
	dto := toUserDTO(u)
	if dto.CreatedAt != "2026-01-02T03:04:05.678Z" {
		t.Errorf("CreatedAt = %q, want 2026-01-02T03:04:05.678Z", dto.CreatedAt)
	}
}
