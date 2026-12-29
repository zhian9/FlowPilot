package user

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flowpilot/flowpilot/backend/internal/response"
)

const (
	minPasswordLen = 8
	maxPasswordLen = 64
	// bcrypt rejects inputs longer than 72 bytes.
	maxPasswordBytes = 72
	maxNicknameRunes = 64
	maxAvatarRunes   = 512
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]{4,32}$`)

// Repository is the persistence surface used by Service.
type Repository interface {
	Create(ctx context.Context, u *User) error
	FindByUsername(ctx context.Context, username string) (*User, error)
	FindByID(ctx context.Context, id int64) (*User, error)
	UpdateProfile(ctx context.Context, u *User) error
	NicknamesByIDs(ctx context.Context, ids []int64) (map[int64]string, error)
}

// Service implements user and authentication business rules.
type Service struct {
	repo    Repository
	tokens  *TokenManager
	limiter *LoginLimiter
}

// NewService creates a Service.
func NewService(repo Repository, tokens *TokenManager, limiter *LoginLimiter) *Service {
	return &Service{repo: repo, tokens: tokens, limiter: limiter}
}

// Register creates a new account.
func (s *Service) Register(ctx context.Context, req RegisterRequest) (UserDTO, error) {
	if !usernamePattern.MatchString(req.Username) {
		return UserDTO{}, response.BadRequest("用户名需为 4～32 位字母、数字或下划线")
	}
	if err := validatePassword(req.Password); err != nil {
		return UserDTO{}, err
	}
	nickname := req.Username
	if req.Nickname != nil {
		nickname = *req.Nickname
		if n := utf8.RuneCountInString(nickname); n < 1 || n > maxNicknameRunes {
			return UserDTO{}, response.BadRequest("昵称长度需为 1～64 个字符")
		}
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		return UserDTO{}, err
	}
	now := time.Now().UTC()
	u := &User{
		Username:     req.Username,
		PasswordHash: &hash,
		Nickname:     nickname,
		AvatarURL:    "",
		Role:         RoleUser,
		Status:       StatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.repo.Create(ctx, u); err != nil {
		if errors.Is(err, ErrUsernameTaken) {
			return UserDTO{}, response.Conflict("用户名已存在")
		}
		return UserDTO{}, err
	}
	return toUserDTO(u), nil
}

// Login verifies credentials and issues a token pair. Failed credential
// attempts are counted per username; once the configured limit is reached
// further attempts return 42901 until the window expires.
func (s *Service) Login(ctx context.Context, req LoginRequest) (TokenPairDTO, error) {
	if strings.TrimSpace(req.Username) == "" || req.Password == "" {
		return TokenPairDTO{}, response.BadRequest("用户名和密码不能为空")
	}
	blocked, err := s.limiter.Blocked(ctx, req.Username)
	if err != nil {
		return TokenPairDTO{}, err
	}
	if blocked {
		return TokenPairDTO{}, response.NewAppError(http.StatusTooManyRequests, response.CodeRateLimited, "登录失败次数过多，请稍后重试")
	}

	u, err := s.repo.FindByUsername(ctx, req.Username)
	if errors.Is(err, ErrNotFound) {
		// Perform a bcrypt comparison against a dummy hash so unknown users
		// and wrong passwords take comparable time.
		VerifyPassword(dummyPasswordHash, req.Password)
		return TokenPairDTO{}, s.failLogin(ctx, req.Username)
	}
	if err != nil {
		return TokenPairDTO{}, err
	}
	if u.PasswordHash == nil || *u.PasswordHash == "" || !VerifyPassword(*u.PasswordHash, req.Password) {
		return TokenPairDTO{}, s.failLogin(ctx, req.Username)
	}
	if u.IsDisabled() {
		return TokenPairDTO{}, response.Forbidden("账号已被禁用")
	}
	if err := s.limiter.Reset(ctx, req.Username); err != nil {
		return TokenPairDTO{}, err
	}
	return s.issuePair(ctx, u)
}

func (s *Service) failLogin(ctx context.Context, username string) error {
	if err := s.limiter.RecordFailure(ctx, username); err != nil {
		return err
	}
	return response.Unauthorized("用户名或密码错误")
}

// Refresh consumes a refresh token (single use) and issues a new token pair.
func (s *Service) Refresh(ctx context.Context, req RefreshRequest) (TokenPairDTO, error) {
	if strings.TrimSpace(req.RefreshToken) == "" {
		return TokenPairDTO{}, response.BadRequest("refreshToken 不能为空")
	}
	userID, err := s.tokens.ConsumeRefresh(ctx, req.RefreshToken)
	if errors.Is(err, ErrTokenInvalid) {
		return TokenPairDTO{}, response.Unauthorized("登录已过期，请重新登录")
	}
	if err != nil {
		return TokenPairDTO{}, err
	}
	u, err := s.repo.FindByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return TokenPairDTO{}, response.Unauthorized("登录凭证无效")
	}
	if err != nil {
		return TokenPairDTO{}, err
	}
	if u.IsDisabled() {
		return TokenPairDTO{}, response.Forbidden("账号已被禁用")
	}
	return s.issuePair(ctx, u)
}

// Logout revokes the supplied refresh token if it belongs to userID.
func (s *Service) Logout(ctx context.Context, userID int64, req RefreshRequest) error {
	if strings.TrimSpace(req.RefreshToken) == "" {
		return response.BadRequest("refreshToken 不能为空")
	}
	if err := s.tokens.Revoke(ctx, userID, req.RefreshToken); err != nil {
		return err
	}
	return nil
}

// GetMe returns the current user.
func (s *Service) GetMe(ctx context.Context, userID int64) (UserDTO, error) {
	u, err := s.repo.FindByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return UserDTO{}, response.Unauthorized("登录凭证无效")
	}
	if err != nil {
		return UserDTO{}, err
	}
	return toUserDTO(u), nil
}

// UpdateMe updates nickname and/or avatarUrl.
func (s *Service) UpdateMe(ctx context.Context, userID int64, req UpdateMeRequest) (UserDTO, error) {
	u, err := s.repo.FindByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return UserDTO{}, response.Unauthorized("登录凭证无效")
	}
	if err != nil {
		return UserDTO{}, err
	}
	changed := false
	if req.Nickname != nil {
		if n := utf8.RuneCountInString(*req.Nickname); n < 1 || n > maxNicknameRunes {
			return UserDTO{}, response.BadRequest("昵称长度需为 1～64 个字符")
		}
		u.Nickname = *req.Nickname
		changed = true
	}
	if req.AvatarURL != nil {
		if utf8.RuneCountInString(*req.AvatarURL) > maxAvatarRunes {
			return UserDTO{}, response.BadRequest("头像地址长度不能超过 512 个字符")
		}
		u.AvatarURL = *req.AvatarURL
		changed = true
	}
	if changed {
		if err := s.repo.UpdateProfile(ctx, u); err != nil {
			return UserDTO{}, err
		}
	}
	return toUserDTO(u), nil
}

// NicknamesByIDs returns user ID -> nickname for the published workflow
// listings and other cross-module display needs.
func (s *Service) NicknamesByIDs(ctx context.Context, ids []int64) (map[int64]string, error) {
	return s.repo.NicknamesByIDs(ctx, ids)
}

// AuthUser is the authenticated identity attached to a request by the auth
// middleware.
type AuthUser struct {
	ID       int64
	Username string
	Nickname string
	Role     string
}

// Authenticate validates an access token and loads the account state.
func (s *Service) Authenticate(ctx context.Context, accessToken string) (AuthUser, error) {
	userID, err := s.tokens.ParseAccess(accessToken)
	if errors.Is(err, ErrTokenExpired) {
		return AuthUser{}, response.NewAppError(http.StatusUnauthorized, response.CodeTokenExpired, "登录已过期")
	}
	if err != nil {
		return AuthUser{}, response.Unauthorized("登录凭证无效")
	}
	u, err := s.repo.FindByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return AuthUser{}, response.Unauthorized("登录凭证无效")
	}
	if err != nil {
		return AuthUser{}, err
	}
	if u.IsDisabled() {
		return AuthUser{}, response.Forbidden("账号已被禁用")
	}
	return AuthUser{ID: u.ID, Username: u.Username, Nickname: u.Nickname, Role: u.Role}, nil
}

func (s *Service) issuePair(ctx context.Context, u *User) (TokenPairDTO, error) {
	accessToken, refreshToken, err := s.tokens.IssuePair(ctx, u.ID)
	if err != nil {
		return TokenPairDTO{}, err
	}
	return TokenPairDTO{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int(s.tokens.AccessTokenTTL() / time.Second),
		User:         toUserDTO(u),
	}, nil
}

func validatePassword(password string) error {
	n := utf8.RuneCountInString(password)
	if n < minPasswordLen || n > maxPasswordLen || len(password) > maxPasswordBytes {
		return response.BadRequest(fmt.Sprintf("密码长度需为 %d～%d 位", minPasswordLen, maxPasswordLen))
	}
	return nil
}
