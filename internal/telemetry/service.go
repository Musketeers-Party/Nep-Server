package telemetry

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/google/uuid"
)

var (
	badEvent = &core.Problem{
		Status:  400,
		Code:    utils.InvalidInput,
		Message: "Invalid telemetry event or batch",
	}
	releasePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,63}$`)
)

type Service struct {
	core.BaseService
	repo *Repository
}

func (s *Service) publishMetrics(ctx context.Context, uptime time.Duration, requests, failures uint64) {
	point := fmt.Sprintf("server requests=%di,errors=%di,uptime=%di",
		requests, failures, int64(uptime.Seconds()))
	stats, err := s.repo.counts(ctx)
	if err != nil {
		s.Logger.Warn("database counts unavailable; check nep_metrics migration")
	} else {
		point += fmt.Sprintf(",active_gems=%di,open_reports=%di,users=%di", stats.ActiveGems, stats.OpenReports, stats.Users)
	}
	if err := s.repo.write(ctx, point); err != nil {
		s.Logger.Warn("could not store server metrics")
	}
}

func (s *Service) collect(ctx context.Context, events []event) error {
	if len(events) < 1 || len(events) > 20 {
		return badEvent
	}
	now := time.Now()
	for i := range events {
		if !events[i].validate(now) {
			return badEvent
		}
	}
	if err := s.repo.store(ctx, events); err != nil {
		s.Logger.Warn("telemetry store unavailable")
		return &core.Problem{
			Status:  503,
			Code:    utils.ServiceUnavailable,
			Message: "Telemetry store unavailable; retry later",
		}
	}
	return nil
}

func (e *event) validate(now time.Time) bool {
	if e.ID == uuid.Nil || !releasePattern.MatchString(e.Release) ||
		e.OccurredAt.Before(now.Add(-48*time.Hour)) || e.OccurredAt.After(now.Add(5*time.Minute)) {
		return false
	}
	allowed := map[string]bool{}
	switch e.Name {
	case "hunt_started.v1":
		allowed["hunt_id"], allowed["distance_band"] = true, true
		if !slices.Contains([]string{"lt100", "100_199", "200_299", "gte300"}, e.Distance) {
			return false
		}
	case "unlock_result.v1":
		allowed["hunt_id"], allowed["outcome"] = true, true
		if !slices.Contains(
			[]string{"unlocked", "expected_rejection", "network_error", "timeout", "server_error"},
			e.Outcome,
		) {
			return false
		}
	case "post_result.v1":
		allowed["action_id"], allowed["outcome"] = true, true
		if !slices.Contains(
			[]string{"created", "expected_rejection", "network_error", "timeout", "server_error"},
			e.Outcome,
		) {
			return false
		}
	case "app_opened.v1":
		allowed["install_id"] = true
	case "location_permission_result.v1", "vote_recorded.v1":
		allowed["outcome"] = true
		options := []string{"granted", "denied"}
		if e.Name == "vote_recorded.v1" {
			options = []string{"good", "trap"}
		}
		if !slices.Contains(options, e.Outcome) {
			return false
		}
	case "report_recorded.v1":
	default:
		return false
	}
	for _, field := range e.fields() {
		if (*field.value != "") != allowed[field.name] {
			return false
		}
		if *field.value != "" && strings.HasSuffix(field.name, "_id") {
			id, err := uuid.Parse(*field.value)
			if err != nil || id == uuid.Nil {
				return false
			}
			*field.value = id.String()
		}
	}
	return true
}
