package gems

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"nep-server/internal/auth"
	"nep-server/internal/storage"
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
	core.BaseService
	repo   *Repository
	images *storage.Pictures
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
	pins, err := s.repo.Nearby(ctx, center)
	if err != nil {
		return nil, err
	}
	for i := range pins {
		pins[i].setDistanceFrom(center)
	}
	return pins, nil
}

func (s *Service) unlock(ctx context.Context, user, id string, fix Fix) (Unlocked, error) {
	gem, err := s.repo.Unlock(ctx, user, id, fix)
	if err != nil {
		return Unlocked{}, err
	}
	gem.setDistanceFrom(fix.Coordinates)
	return gem, nil
}

var imageUnavailable = &core.Problem{Status: 503, Code: utils.ServiceUnavailable, Message: "Gem picture storage is unavailable"}

func (s *Service) uploadImage(ctx context.Context, author, id string, raw []byte) error {
	if s.images == nil {
		return imageUnavailable
	}
	if err := s.repo.checkUpload(ctx, author, id); err != nil {
		return err
	}
	data, format, err := core.EncodePicture(raw, "Gem picture")
	if err != nil {
		return err
	}
	key := id + "/" + uuid.NewString() + "." + format
	contentType := "image/" + format
	if err := s.images.Put(ctx, key, contentType, data); err != nil {
		s.Logger.Warn("Gem picture upload failed")
		return imageUnavailable
	}
	update, err := s.repo.setImage(ctx, author, id, contentType, key)
	if err != nil {
		// A transport timeout may hide a successful commit. Only discard confirmed rejections.
		if _, rejected := err.(*core.Problem); rejected {
			s.removeImage(ctx, key)
		} else {
			s.Logger.Warn("Gem picture update was not acknowledged")
		}
		return err
	}
	if update.PreviousKey != key && strings.HasPrefix(update.PreviousKey, id+"/") {
		s.removeImage(ctx, update.PreviousKey)
	}
	return nil
}

func (s *Service) removeImage(ctx context.Context, key string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := s.images.Remove(cleanup, key); err != nil {
		s.Logger.Warn("Gem picture cleanup failed")
	}
}

func (s *Service) downloadImage(ctx context.Context, user, id string) (*gemImage, error) {
	picture, err := s.repo.image(ctx, user, id)
	if err != nil {
		return nil, err
	}
	if picture == nil {
		return nil, gemProblems[utils.GemUnavailable]
	}
	if picture.ObjectKey == "" && len(picture.Data) > 0 {
		return picture, nil
	}
	if s.images == nil || !strings.HasPrefix(picture.ObjectKey, id+"/") {
		return nil, imageUnavailable
	}
	picture.Data, err = s.images.Get(ctx, picture.ObjectKey)
	if err != nil {
		s.Logger.Warn("Gem picture download failed")
		return nil, imageUnavailable
	}
	return picture, nil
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
