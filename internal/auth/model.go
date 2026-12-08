package auth

import (
	"nep-server/internal/rbac"

	"github.com/golang-jwt/jwt/v5"
)

type account struct {
	ID           string `json:"id"`
	PasswordHash string `json:"password_hash"`
}

type loginInput struct {
	Identifier string `json:"identifier" form:"identifier"`
	Username   string `json:"username"   form:"username"`
	Email      string `json:"email"      form:"email"`
	Password   string `json:"password"   form:"password"`
}

type loginResult struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

type registrationInput struct {
	Username string `json:"username" form:"username"`
	Email    string `json:"email"    form:"email"`
	Password string `json:"password" form:"password"`
}

type changePasswordInput struct {
	CurrentPassword string `json:"current_password" form:"current_password"`
	NewPassword     string `json:"new_password" form:"new_password"`
}

type profile struct {
	ID        string `json:"id"                 format:"uuid"  binding:"required"`
	Username  string `json:"username,omitempty"`
	Email     string `json:"email,omitempty"    format:"email"`
	Anonymous bool   `json:"anonymous"                         binding:"required"`
}

type tokenClaims struct {
	jwt.RegisteredClaims
	Anonymous bool `json:"is_anonymous"`
}

type Identity struct {
	ID        string
	Local     bool
	Anonymous bool
	Role      rbac.Role
}
