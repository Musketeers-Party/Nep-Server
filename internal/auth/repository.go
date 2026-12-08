package auth

import (
	"context"
	"errors"

	"nep-server/internal/rbac"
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
	return r.accountBy(ctx, column, identifier)
}

func (r *Repository) accountBy(ctx context.Context, column, value string) (account, bool, error) {
	row, found, _, err := postgrest.CollectSingleMaybe(ctx, r.client,
		postgrest.From[account]("nep_accounts").Select("id,password_hash").Eq(column, value))
	return row, found, err
}

func (r *Repository) accountRole(ctx context.Context, id string) (rbac.Role, bool, error) {
	row, found, _, err := postgrest.CollectSingleMaybe(ctx, r.client,
		postgrest.From[struct {
			Role rbac.Role `json:"role"`
		}]("nep_accounts").Select("role").Eq("id", id))
	return row.Role, found, err
}

func (r *Repository) replacePassword(ctx context.Context, id, currentHash, newHash string) (bool, error) {
	changed, _, err := postgrest.CollectRaw(ctx, r.client,
		postgrest.RPC[bool]("nep_change_password").Arguments(map[string]any{
			"p_id": id, "p_current_hash": currentHash, "p_new_hash": newHash,
		}).Value())
	return changed, err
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
