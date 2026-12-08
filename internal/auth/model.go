package auth

import "github.com/golang-jwt/jwt/v5"

type account struct {
	ID           string `json:"id"`
	PasswordHash string `json:"password_hash"`
}

type loginInput struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required" format:"password"`
}

type loginResult struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

type registrationInput struct {
	Username string `json:"username" binding:"required" minlength:"3" maxlength:"32"`
	Password string `json:"password" binding:"required" format:"password"`
}

type profile struct {
	ID        string `json:"id" format:"uuid" binding:"required"`
	Username  string `json:"username,omitempty"`
	Anonymous bool   `json:"anonymous" binding:"required"`
}

type tokenClaims struct {
	jwt.RegisteredClaims
	Anonymous bool `json:"is_anonymous"`
}

type identity struct {
	id        string
	local     bool
	anonymous bool
}
