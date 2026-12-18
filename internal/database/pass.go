package database

import (
	"context"
	"time"

	"github.com/supabase/supabase-go/postgrest"
)

type PassStatus struct {
	Plan             string     `json:"plan" enums:"free,pro"`
	CanUploadPicture bool       `json:"can_upload_picture"`
	DailyGemLimit    *int       `json:"daily_gem_limit"`
	GemsPostedToday  int        `json:"gems_posted_today"`
	ResetsAt         time.Time  `json:"resets_at"`
	ProExpiresAt     *time.Time `json:"pro_expires_at,omitempty"`
}

func LoadPass(ctx context.Context, db *postgrest.Client, user string) (*PassStatus, error) {
	pass, _, err := postgrest.CollectRaw(ctx, db,
		postgrest.RPC[*PassStatus]("nep_pass_status").Arguments(map[string]any{"p_id": user}).Value())
	return pass, err
}
