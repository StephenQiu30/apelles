package studio

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

// Handler serves authorized workspace and IP requests.
type Handler struct {
	workspace *application.Access
	projects  *application.Projects
	canons    *application.Canons
	assets    *application.Assets
	policy    *application.AssetPolicy
	episodes  *application.Episodes
}

// NewHandler connects studio routes to their use cases.
func NewHandler(workspace *application.Access, projects *application.Projects, canons *application.Canons, assets *application.Assets, policy *application.AssetPolicy, episodes *application.Episodes) *Handler {
	return &Handler{workspace: workspace, projects: projects, canons: canons, assets: assets, policy: policy, episodes: episodes}
}

// access returns the authenticated user's role for the requested workspace.
// @Summary Check current user's workspace access
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Success 200 {object} AccessResponse
// @Failure 401 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 503 {object} ErrorResponse
// @Router /api/studio/workspaces/{workspaceId}/access [get]
// @ID studioGetWorkspaceAccess
func (h *Handler) access(c *gin.Context) {
	actor := workspaceActor(c)
	c.JSON(http.StatusOK, AccessResponse{WorkspaceID: actor.WorkspaceID, Role: string(actor.Role)})
}

func workspaceActor(c *gin.Context) domain.WorkspaceActor {
	return c.MustGet("studioActor").(domain.WorkspaceActor)
}

func (h *Handler) authorize(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	token, err := c.Cookie(identity.SessionCookieName)
	if err != nil || token == "" {
		writeError(c, identity.ErrInvalidSession)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	actor, err := h.workspace.Authorize(ctx, token, c.Param("workspaceId"))
	cancel()
	if err != nil {
		writeError(c, err)
		return
	}
	c.Set("studioActor", actor)
	c.Next()
}

func writeError(c *gin.Context, err error) {
	status, code := http.StatusServiceUnavailable, "workspace_access_unavailable"
	switch {
	case errors.Is(err, identity.ErrInvalidSession):
		status, code = http.StatusUnauthorized, "authentication_required"
	case errors.Is(err, identity.ErrInactiveAccount), errors.Is(err, domain.ErrMembershipNotFound):
		status, code = http.StatusForbidden, "workspace_access_denied"
	case errors.Is(err, domain.ErrWorkNotFound):
		status, code = http.StatusNotFound, "production_record_not_found"
	case errors.Is(err, domain.ErrWorkConflict):
		status, code = http.StatusConflict, "production_version_conflict"
	case errors.Is(err, domain.ErrWorkInput):
		status, code = http.StatusBadRequest, "invalid_production_input"
	case errors.Is(err, domain.ErrCanonNotFound):
		status, code = http.StatusNotFound, "canon_not_found"
	case errors.Is(err, domain.ErrCanonConflict):
		status, code = http.StatusConflict, "canon_version_conflict"
	case errors.Is(err, application.ErrInvalidCanon):
		status, code = http.StatusBadRequest, "invalid_canon"
	case errors.Is(err, application.ErrInvalidTitle):
		status, code = http.StatusBadRequest, "invalid_ip_title"
	case errors.Is(err, application.ErrIdentityUnavailable):
		code = "identity_unavailable"
	}
	if status == http.StatusServiceUnavailable {
		slog.ErrorContext(c.Request.Context(), "studio request failed", "error", err)
	}
	c.AbortWithStatusJSON(status, ErrorResponse{Error: code})
}
