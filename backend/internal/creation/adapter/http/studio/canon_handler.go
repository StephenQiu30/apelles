package studio

import (
	"net/http"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// CreateCanonRequest describes a new setting and its first draft.
type CreateCanonRequest struct {
	Kind    string `json:"kind" binding:"required" enums:"character,world,timeline"`
	Title   string `json:"title" binding:"required" maxLength:"120"`
	Content string `json:"content" binding:"required"`
}

// CreateCanonVersionRequest describes a new immutable draft.
type CreateCanonVersionRequest struct {
	Content string `json:"content" binding:"required"`
}

// ApproveCanonRequest carries the official version observed by the reviewer.
type ApproveCanonRequest struct {
	ExpectedCurrentID *string `json:"expectedCurrentId" binding:"required"` // Empty string for first approval.
}

// CanonList returns settings and their draft and approval histories.
type CanonList struct {
	Items []domain.Canon `json:"items" binding:"required"`
}

// ConfirmedCanonList contains the current authorized production choices.
type ConfirmedCanonList struct {
	Items []domain.CanonReference `json:"items" binding:"required"`
}

func (h *Handler) registerCanonRoutes(workspace *gin.RouterGroup) {
	workspace.PUT("/ips/:ipId/members/:userId/canon-reviewer", h.grantCanonReviewer)
	workspace.DELETE("/ips/:ipId/members/:userId/canon-reviewer", h.revokeCanonReviewer)
	canons := workspace.Group("/ips/:ipId/canons")
	canons.GET("", h.listCanons)
	canons.POST("", h.createCanon)
	canons.GET("/confirmed", h.listConfirmedCanons)
	canons.POST("/:canonId/versions", h.createCanonVersion)
	canons.POST("/:canonId/versions/:versionId/approval", h.approveCanon)
	canons.GET("/:canonId/versions/:versionId", h.getCanonReference)
}

// @Summary List an IP's settings and version histories
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Success 200 {object} CanonList
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListCanons
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/canons [get]
func (h *Handler) listCanons(c *gin.Context) {
	items, err := h.canons.ListCanons(c.Request.Context(), workspaceActor(c), c.Param("ipId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, CanonList{Items: items})
}

// @Summary Create a setting with its first draft
// @Security SessionCookie
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param body body CreateCanonRequest true "Setting and first version"
// @Success 201 {object} domain.Canon
// @Failure 400,401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioCreateCanon
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/canons [post]
func (h *Handler) createCanon(c *gin.Context) {
	var req CreateCanonRequest
	if httpapi.DecodeJSON(c, &req) != nil {
		writeError(c, application.ErrInvalidCanon)
		return
	}
	item, err := h.canons.CreateCanon(c.Request.Context(), workspaceActor(c), c.Param("ipId"), req.Kind, req.Title, req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, item)
}

// @Summary Submit another draft for a setting
// @Security SessionCookie
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param canonId path string true "Setting ID"
// @Param body body CreateCanonVersionRequest true "New version"
// @Success 201 {object} domain.CanonVersion
// @Failure 400,401,403,404,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioCreateCanonVersion
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/canons/{canonId}/versions [post]
func (h *Handler) createCanonVersion(c *gin.Context) {
	var req CreateCanonVersionRequest
	if httpapi.DecodeJSON(c, &req) != nil {
		writeError(c, application.ErrInvalidCanon)
		return
	}
	v, err := h.canons.CreateCanonVersion(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("canonId"), req.Content)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, v)
}

// @Summary Approve a setting version against the expected current version
// @Security SessionCookie
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param canonId path string true "Setting ID"
// @Param versionId path string true "Candidate version ID"
// @Param body body ApproveCanonRequest true "Previously observed current version ID"
// @Success 200 {object} domain.CanonVersion
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioApproveCanon
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/canons/{canonId}/versions/{versionId}/approval [post]
func (h *Handler) approveCanon(c *gin.Context) {
	var req ApproveCanonRequest
	if httpapi.DecodeJSON(c, &req) != nil {
		writeError(c, application.ErrInvalidCanon)
		return
	}
	v, err := h.canons.ApproveCanon(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("canonId"), c.Param("versionId"), *req.ExpectedCurrentID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}

// @Summary List currently approved versions for production
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Success 200 {object} ConfirmedCanonList
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListConfirmedCanons
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/canons/confirmed [get]
func (h *Handler) listConfirmedCanons(c *gin.Context) {
	items, err := h.canons.ListConfirmedCanons(c.Request.Context(), workspaceActor(c), c.Param("ipId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, ConfirmedCanonList{Items: items})
}

// @Summary Resolve an exact approved setting version
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param canonId path string true "Setting ID"
// @Param versionId path string true "Referenced version ID"
// @Success 200 {object} domain.CanonReference
// @Failure 401,403,404,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioGetCanonReference
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/canons/{canonId}/versions/{versionId} [get]
func (h *Handler) getCanonReference(c *gin.Context) {
	ref, err := h.canons.ReadCanon(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("canonId"), c.Param("versionId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, ref)
}

// @Summary Grant setting review permission for an assigned IP member
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param userId path string true "Assigned member ID"
// @Success 204
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioGrantCanonReviewer
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/members/{userId}/canon-reviewer [put]
func (h *Handler) grantCanonReviewer(c *gin.Context) {
	h.setCanonReviewer(c, true)
}

// @Summary Revoke setting review permission for an assigned IP member
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param userId path string true "Assigned member ID"
// @Success 204
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioRevokeCanonReviewer
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/members/{userId}/canon-reviewer [delete]
func (h *Handler) revokeCanonReviewer(c *gin.Context) {
	h.setCanonReviewer(c, false)
}

func (h *Handler) setCanonReviewer(c *gin.Context, granted bool) {
	err := h.canons.SetCanonReviewer(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("userId"), granted)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
