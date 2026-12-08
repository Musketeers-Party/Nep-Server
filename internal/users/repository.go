package users

import (
	"context"
	"errors"

	"nep-server/internal/auth"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/supabase/supabase-go/postgrest"
)

type Repository struct {
	client *postgrest.Client
}

func (r *Repository) profile(ctx context.Context, who auth.Identity) (profileRecord, error) {
	return profileRPC[profileRecord](ctx, r, "nep_user_profile", map[string]any{
		"p_id": who.ID, "p_local": who.Local,
	})
}

func (r *Repository) updateUsername(ctx context.Context, who auth.Identity, username string) (profileRecord, error) {
	return profileRPC[profileRecord](ctx, r, "nep_update_username", map[string]any{
		"p_id": who.ID, "p_local": who.Local, "p_username": username,
	})
}

func (r *Repository) setAvatar(ctx context.Context, who auth.Identity, key string) (avatarUpdate, error) {
	return profileRPC[avatarUpdate](ctx, r, "nep_set_avatar", map[string]any{
		"p_id": who.ID, "p_local": who.Local, "p_key": key,
	})
}

func profileRPC[T any](ctx context.Context, r *Repository, name string, args map[string]any) (T, error) {
	value, _, err := postgrest.CollectRaw(ctx, r.client, postgrest.RPC[T](name).Arguments(args).Value())
	var failure *postgrest.Error
	if errors.As(err, &failure) && failure.Code == "P0001" {
		switch utils.Code(failure.Message) {
		case utils.NotFound:
			return value, &core.Problem{Status: 404, Code: utils.NotFound, Message: "Account not found"}
		case utils.UsernameTaken:
			return value, &core.Problem{Status: 409, Code: utils.UsernameTaken, Message: "Username is already taken"}
		}
	}
	return value, err
}
