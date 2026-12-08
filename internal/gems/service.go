package gems

import (
	"context"
	"strings"
	"unicode/utf8"

	"nep-server/internal/auth"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/google/uuid"
)

var invalid = &core.Problem{
	Status:  400,
	Code:    utils.InvalidInput,
	Message: "Invalid request fields",
}

type Service struct {
	repo *Repository
}

func (s *Service) policy() policy {
	return policy{
		UnlockRadiusM: 20, MaxAccuracyM: 15, MaxFixAgeSeconds: 30,
		BaseTTLSeconds: 86400, GoodDeltaSeconds: 7200,
		TrapDeltaSeconds: -14400, ExpiryCapSeconds: 30 * 86400,
		Categories: []string{"scenery", "food", "story", "other"},
	}
}

func (s *Service) nearby(ctx context.Context, center Coordinates) ([]Pin, error) {
	return s.repo.Nearby(ctx, center)
}

func (s *Service) unlock(ctx context.Context, user, id string, fix Fix) (Unlocked, error) {
	return s.repo.Unlock(ctx, user, id, fix)
}

func (s *Service) create(ctx context.Context, author auth.Identity, input postInput) (CreatedGem, error) {
	message := strings.TrimSpace(input.Message)
	if message == "" || strings.ContainsRune(message, 0) ||
		utf8.RuneCountInString(message) > 280 {
		return CreatedGem{}, invalid
	}
	requestID := input.RequestID
	if requestID == uuid.Nil {
		var err error
		requestID, err = uuid.NewRandom()
		if err != nil {
			return CreatedGem{}, err
		}
	}
	pin, err := s.repo.CreateGem(ctx, author, requestID.String(), input.Category, message, input.Fix, input.ExpiresAt)
	return CreatedGem{Pin: pin, RequestID: requestID}, err
}

func (s *Service) rate(ctx context.Context, user, id string, input ratingInput) (Rating, error) {
	if input.Choice != "good" && input.Choice != "trap" {
		return Rating{}, invalid
	}
	return s.repo.Rate(ctx, user, id, input.Choice)
}

func (s *Service) report(
	ctx context.Context,
	user, id string,
	input reportInput,
) (ReportResult, error) {
	switch input.Reason {
	case "unsafe", "spam", "abuse", "other":
	default:
		return ReportResult{}, invalid
	}
	recorded, err := s.repo.Report(ctx, user, id, input.Reason)
	return ReportResult{Recorded: recorded}, err
}
