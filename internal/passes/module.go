package passes

import (
	"time"

	"nep-server/internal/app"
	"nep-server/internal/auth"
	"nep-server/internal/database"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/supabase/supabase-go/postgrest"
)

type Module struct {
	core.BaseHandler
	db          *postgrest.Client
	demoEnabled bool
}

func NewModule(c *app.Container) *Module {
	return &Module{
		BaseHandler: core.NewBaseHandler(c.Logger.With("module", "passes")),
		db:          c.DB,
		demoEnabled: c.Config.Environment == "qa",
	}
}

func (m *Module) Register(api *gin.RouterGroup) {
	api.GET("/pass", core.Limit(m.BaseHandler, 60, auth.Subject), m.status)
	api.POST("/pass/checkout", core.Limit(m.BaseHandler, 5, auth.Subject), m.checkout)
}

// @Summary Get current pass and Gem allowance
// @Tags Passes
// @Produce json
// @Security BearerAuth
// @Success 200 {object} core.APIResponse{data=database.PassStatus}
// @Failure 401,403,404,429,503 {object} core.APIResponse
// @Router /v1/pass [get]
func (m *Module) status(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	pass, err := database.LoadPass(c.Request.Context(), m.db, auth.Subject(c))
	switch {
	case err != nil:
		m.RespondError(c, &core.Problem{Status: 503, Code: utils.ServiceUnavailable, Message: "Unable to check pass status"})
	case pass == nil:
		m.RespondError(c, &core.Problem{Status: 404, Code: utils.NotFound, Message: "Account not found"})
	default:
		m.JSON(c, 200, utils.Success, "Pass loaded", pass)
	}
}

// @Summary Simulate a 30-day Pro Pass purchase
// @Description QA only. Waits five seconds, grants or extends Pro Pass without charging money, and returns the current pass.
// @Tags Passes
// @Produce json
// @Security BearerAuth
// @Param Idempotency-Key header string false "Reuse the same UUID when retrying a demo purchase"
// @Success 200 {object} core.APIResponse{data=database.PassStatus}
// @Failure 400,401,403,429,503 {object} core.APIResponse
// @Router /v1/pass/checkout [post]
func (m *Module) checkout(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if !m.demoEnabled {
		m.RespondError(c, &core.Problem{Status: 503, Code: utils.ServiceUnavailable, Message: "Demo checkout is disabled"})
		return
	}
	caller := auth.CurrentIdentity(c)
	if caller.Anonymous {
		m.RespondError(c, &core.Problem{Status: 403, Code: utils.Forbidden, Message: "Sign in to a registered account to buy Pro Pass"})
		return
	}
	var paymentID uuid.UUID
	if key := c.GetHeader("Idempotency-Key"); key != "" {
		id, err := uuid.Parse(key)
		if err != nil || id == uuid.Nil {
			m.RespondError(c, &core.Problem{Status: 400, Code: utils.InvalidInput, Message: "Idempotency-Key must be a UUID"})
			return
		}
		paymentID = id
	} else {
		paymentID = uuid.New()
	}
	ctx := c.Request.Context()
	select {
	case <-ctx.Done():
		m.RespondError(c, &core.Problem{Status: 503, Code: utils.ServiceUnavailable, Message: "Demo checkout cancelled"})
		return
	case <-time.After(5 * time.Second):
	}
	_, _, err := postgrest.CollectRaw(ctx, m.db, postgrest.RPC[bool]("nep_apply_pro_payment").Arguments(map[string]any{
		"p_user": caller.ID, "p_session": "demo:" + caller.ID + ":" + paymentID.String(),
	}).Value())
	if err != nil {
		m.RespondError(c, &core.Problem{Status: 503, Code: utils.ServiceUnavailable, Message: "Unable to apply demo payment"})
		return
	}
	m.status(c)
}
