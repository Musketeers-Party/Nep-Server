package auth

import (
	"context"

	"nep-server/internal/rbac"

	"github.com/supabase/supabase-go/postgrest"
)

type Repository struct {
	client *postgrest.Client
}

func (r *Repository) accountRole(ctx context.Context, id string) (rbac.Role, error) {
	role, _, err := postgrest.CollectRaw(
		ctx,
		r.client,
		postgrest.RPC[rbac.Role]("nep_account_role").
			Arguments(map[string]any{"p_id": id}).Value(),
	)
	return role, err
}
