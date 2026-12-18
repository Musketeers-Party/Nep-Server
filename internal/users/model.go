package users

import "nep-server/internal/database"

type Profile struct {
	ID        string               `json:"id" format:"uuid" binding:"required"`
	Username  string               `json:"username,omitempty"`
	Email     string               `json:"email,omitempty" format:"email"`
	AvatarURL string               `json:"avatar_url,omitempty"`
	Anonymous bool                 `json:"anonymous" binding:"required"`
	Pass      *database.PassStatus `json:"pass,omitempty"`
}

type profileRecord struct {
	ID        string               `json:"id"`
	Username  string               `json:"username"`
	Email     string               `json:"email"`
	AvatarKey string               `json:"avatar_key"`
	Pass      *database.PassStatus `json:"pass"`
}

type avatarUpdate struct {
	Profile  profileRecord `json:"profile"`
	Previous string        `json:"previous_avatar_key"`
}

type usernameInput struct {
	Username string `json:"username" binding:"required" minlength:"3" maxlength:"32"`
}
