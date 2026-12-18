package gems

import (
	"time"

	"github.com/google/uuid"
)

type Coordinates struct {
	Latitude  *float64 `json:"latitude"  binding:"required" minimum:"-90"  maximum:"90"`
	Longitude *float64 `json:"longitude" binding:"required" minimum:"-180" maximum:"180"`
}

type Fix struct {
	Coordinates
	AccuracyM *float64 `json:"accuracy_m" binding:"required" minimum:"0" maximum:"15"`
	// CapturedAt is the RFC 3339 time of the GPS fix. Use a fix no more than 30 seconds old.
	CapturedAt time.Time `json:"captured_at" binding:"required" format:"date-time"`
}

type Pin struct {
	ID        string    `json:"id"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Category  string    `json:"category"`
	Hint      string    `json:"hint"`
	DistanceM float64   `json:"distance_m"`
	ExpiresAt time.Time `json:"expires_at" format:"date-time"`
	Seeded    bool      `json:"seeded"`
}

type Unlocked struct {
	Pin
	Message  string  `json:"message"`
	Rating   *string `json:"rating,omitempty"`
	HasImage bool    `json:"has_image"`
}

type gemImage struct {
	ContentType string `json:"content_type"`
	ObjectKey   string `json:"object_key"`
	Data        []byte `json:"data"`
}

type imageUpdate struct {
	PreviousKey string `json:"previous_key"`
}

type Rating struct {
	ExpiresAt time.Time `json:"expires_at" format:"date-time"`
	Recorded  bool      `json:"recorded"`
}

type CreatedGem struct {
	Pin
	RequestID uuid.UUID `json:"request_id" format:"uuid"`
}

type ReportResult struct {
	Recorded bool `json:"recorded"`
}

type postInput struct {
	ExpiresAt *time.Time `json:"expires_at,omitempty" format:"date-time"`
	Fix       Fix        `json:"fix"        binding:"required"`
	Message   string     `json:"message"    binding:"required" maxlength:"280"`
	Category  string     `json:"category"   binding:"required"                 enums:"scenery,food,story,other"`
	// RequestID is optional. Send the same ID when retrying a post that must not be duplicated.
	RequestID uuid.UUID `json:"request_id,omitempty" format:"uuid"`
}

type ratingInput struct {
	Choice string `json:"choice" binding:"required" enums:"good,trap"`
}

type reportInput struct {
	Reason string `json:"reason" binding:"required" enums:"unsafe,spam,abuse,other"`
}

type policy struct {
	UnlockRadiusM    int      `json:"unlock_radius_m"`
	MaxAccuracyM     int      `json:"max_accuracy_m"`
	MaxFixAgeSeconds int      `json:"max_fix_age_seconds"`
	BaseTTLSeconds   int      `json:"base_ttl_seconds"`
	GoodDeltaSeconds int      `json:"good_delta_seconds"`
	TrapDeltaSeconds int      `json:"trap_delta_seconds"`
	ExpiryCapSeconds int      `json:"expiry_cap_seconds"`
	Categories       []string `json:"categories"`
}
