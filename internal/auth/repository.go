package auth

import (
	"context"
	"errors"

	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/supabase/supabase-go/postgrest"
)

type Repository struct {
	client *postgrest.Client
}

func (r *Repository) account(ctx context.Context, identifier string, isEmail bool) (account, bool, error) {
	column := "username"
	if isEmail {
		column = "email"
	}
	row, found, _, err := postgrest.CollectSingleMaybe(ctx, r.client,
		postgrest.From[account]("nep_accounts").Select("id,password_hash").Eq(column, identifier))
	return row, found, err
}

func (r *Repository) createAccount(ctx context.Context, username, email, passwordHash string) (profile, error) {
	created, _, err := postgrest.CollectRaw(ctx, r.client,
		postgrest.RPC[profile]("nep_register_account").Arguments(map[string]any{
			"p_username": username, "p_email": email, "p_hash": passwordHash,
		}).Value())
	var dbErr *postgrest.Error
	if errors.As(err, &dbErr) && dbErr.Code == "P0001" {
		switch utils.Code(dbErr.Message) {
		case utils.UsernameTaken:
			return profile{}, &core.Problem{Status: 409, Code: utils.UsernameTaken, Message: "Username is already taken"}
		case utils.EmailTaken:
			return profile{}, &core.Problem{Status: 409, Code: utils.EmailTaken, Message: "Email is already taken"}
		}
	}
	return created, err
}

func (r *Repository) profile(ctx context.Context, id string) (profile, bool, error) {
	row, found, _, err := postgrest.CollectSingleMaybe(ctx, r.client,
		postgrest.From[profile]("nep_accounts").Select("id,username,email").Eq("id", id))
	return row, found, err
}
