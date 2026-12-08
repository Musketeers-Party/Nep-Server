package telemetry

import (
	"time"

	"github.com/google/uuid"
)

type event struct {
	ID         uuid.UUID `json:"event_id" binding:"required" format:"uuid"`
	Name       string    `json:"name" binding:"required" enums:"hunt_started.v1,unlock_result.v1,post_result.v1,app_opened.v1,location_permission_result.v1,vote_recorded.v1,report_recorded.v1"`
	OccurredAt time.Time `json:"occurred_at" binding:"required"`
	Release    string    `json:"app_release" binding:"required" maxlength:"64"`
	HuntID     string    `json:"hunt_id,omitempty" format:"uuid"`
	ActionID   string    `json:"action_id,omitempty" format:"uuid"`
	InstallID  string    `json:"install_id,omitempty" format:"uuid"`
	Distance   string    `json:"distance_band,omitempty" enums:"lt100,100_199,200_299,gte300"`
	Outcome    string    `json:"outcome,omitempty"`
}

type batchInput struct {
	Events []event `json:"events" binding:"required,min=1,max=20"`
}

type eventField struct {
	name  string
	value *string
}

func (e *event) fields() [5]eventField {
	return [5]eventField{
		{"hunt_id", &e.HuntID},
		{"action_id", &e.ActionID},
		{"install_id", &e.InstallID},
		{"distance_band", &e.Distance},
		{"outcome", &e.Outcome},
	}
}
