package user

import "github.com/flowpilot/flowpilot/backend/internal/response"

// RegisterRequest is the body of POST /auth/register.
type RegisterRequest struct {
	Username string  `json:"username"`
	Password string  `json:"password"`
	Nickname *string `json:"nickname"`
}

// LoginRequest is the body of POST /auth/login.
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// RefreshRequest is the body of POST /auth/refresh and POST /auth/logout.
type RefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

// UpdateMeRequest is the body of PATCH /users/me. Absent or null fields are
// left unchanged.
type UpdateMeRequest struct {
	Nickname  *string `json:"nickname"`
	AvatarURL *string `json:"avatarUrl"`
}

// UserDTO is the API representation of a user (OpenAPI User schema).
type UserDTO struct {
	ID        int64   `json:"id"`
	Username  string  `json:"username"`
	Email     *string `json:"email"`
	Nickname  string  `json:"nickname"`
	AvatarURL string  `json:"avatarUrl"`
	Role      string  `json:"role"`
	CreatedAt string  `json:"createdAt"`
}

// TokenPairDTO is the API representation of a token pair (OpenAPI TokenPair).
type TokenPairDTO struct {
	AccessToken  string  `json:"accessToken"`
	RefreshToken string  `json:"refreshToken"`
	TokenType    string  `json:"tokenType"`
	ExpiresIn    int     `json:"expiresIn"`
	User         UserDTO `json:"user"`
}

func toUserDTO(u *User) UserDTO {
	return UserDTO{
		ID:        u.ID,
		Username:  u.Username,
		Email:     u.Email,
		Nickname:  u.Nickname,
		AvatarURL: u.AvatarURL,
		Role:      u.Role,
		CreatedAt: response.FormatTime(u.CreatedAt),
	}
}
