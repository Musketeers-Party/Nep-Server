package users

import (
	"context"
	"strings"
	"time"

	"nep-server/internal/auth"
	"nep-server/internal/storage"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/google/uuid"
)

type Service struct {
	core.BaseService
	repo      *Repository
	avatars   *storage.Pictures
	avatarURL string
}

func (s *Service) me(ctx context.Context, who auth.Identity) (Profile, error) {
	record, err := s.repo.profile(ctx, who)
	return s.profile(record, who), err
}

func (s *Service) updateUsername(ctx context.Context, who auth.Identity, username string) (Profile, error) {
	username, ok := utils.NormalizeUsername(username)
	if !ok {
		return Profile{}, &core.Problem{Status: 400, Code: utils.InvalidInput,
			Message: "Username must be 3–32 letters, numbers, or ._- (start alphanumeric)"}
	}
	record, err := s.repo.updateUsername(ctx, who, username)
	return s.profile(record, who), err
}

func (s *Service) usernameAvailable(ctx context.Context, username string) (bool, error) {
	username, ok := utils.NormalizeUsername(username)
	if !ok {
		return false, &core.Problem{Status: 400, Code: utils.InvalidInput,
			Message: "Username must be 3–32 letters, numbers, or ._- (start alphanumeric)"}
	}
	return s.repo.usernameAvailable(ctx, username)
}

func (s *Service) updateAvatar(ctx context.Context, who auth.Identity, raw []byte) (Profile, error) {
	if s.avatars == nil {
		return Profile{}, &core.Problem{Status: 503, Code: utils.ServiceUnavailable, Message: "Avatar storage is unavailable"}
	}
	data, format, err := core.EncodePicture(raw, "Avatar")
	if err != nil {
		return Profile{}, err
	}
	prefix := "supabase/" + who.ID + "/"
	key := prefix + uuid.NewString() + "." + format
	if err := s.avatars.Put(ctx, key, "image/"+format, data); err != nil {
		s.Logger.Warn("avatar upload failed")
		return Profile{}, &core.Problem{Status: 503, Code: utils.ServiceUnavailable, Message: "Avatar storage is unavailable"}
	}
	update, err := s.repo.setAvatar(ctx, who, key)
	if err != nil {
		// A timed-out RPC might have committed; keep the uploaded object in that case.
		s.Logger.Warn("avatar profile update was not acknowledged")
		return Profile{}, err
	}
	if update.Previous != key && strings.HasPrefix(update.Previous, prefix) {
		cleanup, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if err := s.avatars.Remove(cleanup, update.Previous); err != nil {
			s.Logger.Warn("previous avatar cleanup failed")
		}
	}
	return s.profile(update.Profile, who), nil
}

func (s *Service) profile(row profileRecord, who auth.Identity) Profile {
	result := Profile{ID: row.ID, Username: row.Username, Email: row.Email, Anonymous: who.Anonymous, Pass: row.Pass}
	if row.AvatarKey != "" {
		result.AvatarURL = s.avatarURL + row.AvatarKey
	}
	return result
}
