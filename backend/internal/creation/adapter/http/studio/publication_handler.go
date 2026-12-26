package studio

import (
	"strings"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

type PublishRequest struct {
	domain.ReleaseCopy
	ExpectedReleaseID *string `json:"expectedReleaseId" binding:"required"`
}
type WithdrawRequest struct {
	ExpectedReleaseID string `json:"expectedReleaseId" binding:"required"`
	Reason            string `json:"reason" binding:"required,max=1000"`
}

// @Summary Read the owner's current publication state and its audit history
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Identifier"
// @Param ipId path string true "Identifier"
// @Param workId path string true "Identifier"
// @Success 200 {object} domain.PublicationState
// @Failure 401,403,404,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioGetPublication
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/publication [get]
func (api deliveryHandler) publicationState(c *gin.Context) {
	state, err := api.d.PublicationState(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("workId"))
	if err != nil {
		deliveryError(c, err)
		return
	}
	c.JSON(200, state)
}

// @Summary Preview the visitor-visible fields of a reviewed film before publication
// @Security SessionCookie
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Identifier"
// @Param ipId path string true "Identifier"
// @Param workId path string true "Identifier"
// @Param renderId path string true "Identifier"
// @Param body body domain.ReleaseCopy true "Proposed public information"
// @Success 200 {object} domain.Release
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioPreviewPublication
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/renders/{renderId}/publication-preview [post]
func (api deliveryHandler) previewPublication(c *gin.Context) {
	var copy domain.ReleaseCopy
	if httpapi.DecodeJSON(c, &copy) != nil || strings.TrimSpace(copy.Intro) == "" || strings.TrimSpace(copy.Breakdown) == "" {
		deliveryError(c, domain.ErrWorkInput)
		return
	}
	item, err := api.d.PreviewRelease(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("workId"), c.Param("renderId"), copy)
	if err != nil {
		deliveryError(c, err)
		return
	}
	item.MediaURL = strings.TrimSuffix(c.Request.URL.EscapedPath(), "/publication-preview") + "/media"
	c.JSON(200, item)
}

// @Summary Read an IP's currently published films and approved presentation
// @Tags works
// @Produce json
// @Param publicIpId path string true "Public IP identifier"
// @Success 200 {object} domain.PublicIP
// @Failure 404,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID getPublishedIP
// @Router /api/ips/{publicIpId} [get]
func (api deliveryHandler) publicIP(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	page, err := api.d.PublicIP(c.Request.Context(), c.Param("publicIpId"))
	if err != nil {
		deliveryError(c, err)
		return
	}
	c.JSON(200, page)
}
