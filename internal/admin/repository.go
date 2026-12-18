package admin

import (
	"context"
	"encoding/json"
	"errors"

	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/supabase/supabase-go/postgrest"
)

type Repository struct{ client *postgrest.Client }

func (r Repository) run(ctx context.Context, actor, action string, target *string, data any, offset int) (json.RawMessage, error) {
	args := map[string]any{"p_actor": actor, "p_action": action, "p_target": target, "p_data": data, "p_offset": offset}
	result, _, err := postgrest.CollectRaw(ctx, r.client, postgrest.RPC[json.RawMessage]("nep_admin").Arguments(args).Value())
	var failure *postgrest.Error
	if errors.As(err, &failure) && failure.Code == "P0001" {
		switch failure.Message {
		case "NOT_FOUND":
			return nil, &core.Problem{Status: 404, Code: utils.NotFound, Message: "Not found"}
		case "INVALID_INPUT":
			return nil, &core.Problem{Status: 400, Code: utils.InvalidInput, Message: "Invalid operator input"}
		case "INVALID_EXPIRY":
			return nil, &core.Problem{Status: 400, Code: utils.InvalidExpiry, Message: "Expiry must be in the future and within 30 days of Gem creation"}
		case "OUTSIDE_ZONE":
			return nil, &core.Problem{Status: 403, Code: utils.OutsideZone, Message: "Location must be in an approved zone"}
		}
	}
	return result, err
}
