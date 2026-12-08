package gems

import (
	"context"
	"errors"
	"time"

	"nep-server/internal/auth"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/supabase/supabase-go/postgrest"
)

type Repository struct {
	client *postgrest.Client
}

func (r *Repository) Nearby(ctx context.Context, center Coordinates) ([]Pin, error) {
	return rpc[[]Pin](ctx, r, "nep_nearby", map[string]any{"p_center": center})
}

func (r *Repository) Unlock(ctx context.Context, user, id string, fix Fix) (Unlocked, error) {
	return rpc[Unlocked](
		ctx,
		r,
		"nep_unlock",
		map[string]any{"p_user": user, "p_id": id, "p_fix": fix},
	)
}

func (r *Repository) CreateGem(
	ctx context.Context,
	author auth.Identity,
	requestID, category, message string,
	fix Fix,
	expiresAt *time.Time,
) (Pin, error) {
	return rpc[Pin](ctx, r, "nep_post", map[string]any{
		"p_user":       author.ID,
		"p_request":    requestID,
		"p_category":   category,
		"p_message":    message,
		"p_fix":        fix,
		"p_expires_at": expiresAt,
	})
}

func (r *Repository) Rate(ctx context.Context, user, id, choice string) (Rating, error) {
	return rpc[Rating](
		ctx,
		r,
		"nep_rate",
		map[string]any{"p_user": user, "p_id": id, "p_choice": choice},
	)
}

func (r *Repository) Report(ctx context.Context, user, id, reason string) (bool, error) {
	return rpc[bool](
		ctx,
		r,
		"nep_report",
		map[string]any{"p_user": user, "p_id": id, "p_reason": reason},
	)
}

func rpc[T any](ctx context.Context, r *Repository, name string, args map[string]any) (T, error) {
	value, _, err := postgrest.CollectRaw(
		ctx,
		r.client,
		postgrest.RPC[T](name).Arguments(args).Value(),
	)
	if failure, ok := errors.AsType[*postgrest.Error](err); ok {
		if problem, ok := gemProblems[utils.Code(failure.Message)]; ok && failure.Code == "P0001" {
			return value, problem
		}
	}
	return value, err
}

var gemProblems = map[utils.Code]*core.Problem{
	utils.InvalidExpiry: {
		Status:  400,
		Code:    utils.InvalidExpiry,
		Message: "Expiry must be in the future and no more than 30 days after creation",
	},
	utils.Unauthorized: {
		Status:  401,
		Code:    utils.Unauthorized,
		Message: "Gem author account does not exist",
	},
	utils.InvalidInput: {
		Status:  400,
		Code:    utils.InvalidInput,
		Message: "Invalid request fields",
	},
	utils.LowAccuracy: {
		Status:  400,
		Code:    utils.LowAccuracy,
		Message: "A more accurate location fix is required",
	},
	utils.StaleFix: {
		Status:  400,
		Code:    utils.StaleFix,
		Message: "A fresh location fix is required",
	},
	utils.OutOfRange: {
		Status:  403,
		Code:    utils.OutOfRange,
		Message: "Move closer to the Gem",
	},
	utils.OutsideZone: {
		Status:  403,
		Code:    utils.OutsideZone,
		Message: "Location is outside approved areas",
	},
	utils.NotUnlocked: {
		Status:  403,
		Code:    utils.NotUnlocked,
		Message: "Unlock this Gem first",
	},
	utils.GemUnavailable: {
		Status:  404,
		Code:    utils.GemUnavailable,
		Message: "Gem is unavailable",
	},
	utils.AlreadyRated: {
		Status:  409,
		Code:    utils.AlreadyRated,
		Message: "You already rated this Gem",
	},
	utils.IdempotencyConflict: {
		Status:  409,
		Code:    utils.IdempotencyConflict,
		Message: "Request ID was used for a different post",
	},
}
