package admin

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"nep-server/internal/utils"
	"nep-server/pkg/core"
)

var invalid = &core.Problem{Status: 400, Code: utils.InvalidInput, Message: "Invalid operator input"}

type gemInput struct {
	Category  string     `json:"category"`
	Message   string     `json:"message"`
	Latitude  *float64   `json:"latitude"`
	Longitude *float64   `json:"longitude"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type reportInput struct {
	Resolved *bool `json:"resolved"`
}

type accessInput struct {
	Restricted *bool `json:"restricted"`
}

type Service struct {
	repo Repository
}

func (s Service) saveGem(ctx context.Context, actor, action string, id *string, input gemInput) (json.RawMessage, error) {
	input.Message = strings.TrimSpace(input.Message)
	if input.Message == "" || strings.ContainsRune(input.Message, 0) || utf8.RuneCountInString(input.Message) > 280 ||
		input.Latitude == nil || *input.Latitude < -90 || *input.Latitude > 90 ||
		input.Longitude == nil || *input.Longitude < -180 || *input.Longitude > 180 {
		return nil, invalid
	}
	switch input.Category {
	case "scenery", "food", "story", "other":
	default:
		return nil, invalid
	}
	return s.repo.run(ctx, actor, action, id, input, 0)
}

type Metrics struct {
	started  time.Time
	requests atomic.Uint64
	failures atomic.Uint64
}

func (m *Metrics) Record(status int) {
	m.requests.Add(1)
	if status >= 500 {
		m.failures.Add(1)
	}
}
