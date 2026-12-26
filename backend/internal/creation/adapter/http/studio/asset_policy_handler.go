package studio

import (
	"errors"
	"net/http"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// SetAssetPurposeRequest records one explicitly selected use against the observed revision.
type SetAssetPurposeRequest struct {
	Purpose          string `json:"purpose" binding:"required" enums:"browse,production,public_browse,download,remix,publish"`
	Decision         string `json:"decision" binding:"required" enums:"approve,open,withdraw"`
	ExpectedRevision *int64 `json:"expectedRevision" binding:"required" minimum:"0"`
}

// AssetPolicyAuditResponse lists the decisions made by IP owners.
type AssetPolicyAuditResponse struct {
	Items []domain.PolicyEvent `json:"items" binding:"required"`
}

func (h *Handler) registerPolicyRoutes(workspace *gin.RouterGroup) {
	version := workspace.Group("/ips/:ipId/assets/:assetVersionId")
	version.GET("/policy", h.getAssetPolicy)
	version.PUT("/policy", h.setAssetPurpose)
	version.GET("/policy/audit", h.listAssetPolicyAudit)
	version.GET("/authorization", h.authorizeAsset)
}

func writeAssetPolicyError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, application.ErrInvalidAssetDecision):
		httpapi.Fail(c, http.StatusBadRequest, "invalid_asset_decision", "")
	case errors.Is(err, application.ErrAssetPolicyConflict):
		httpapi.Fail(c, http.StatusConflict, "asset_policy_conflict", "")
	default:
		writeError(c, err)
	}
}

// @Summary Get a version's current asset policy as the IP owner
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param assetVersionId path string true "Asset version ID"
// @Success 200 {object} domain.AssetPolicy
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioGetAssetPolicy
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/assets/{assetVersionId}/policy [get]
func (h *Handler) getAssetPolicy(c *gin.Context) {
	policy, err := h.policy.GetAssetPolicy(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("assetVersionId"))
	if err != nil {
		writeAssetPolicyError(c, err)
		return
	}
	c.JSON(http.StatusOK, policy)
}

// @Summary Approve, open or withdraw an asset use as the IP owner
// @Security SessionCookie
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param assetVersionId path string true "Asset version ID"
// @Param body body SetAssetPurposeRequest true "Decision for one use"
// @Success 200 {object} domain.AssetPolicy
// @Failure 400,401,403,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioSetAssetPurpose
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/assets/{assetVersionId}/policy [put]
func (h *Handler) setAssetPurpose(c *gin.Context) {
	var req SetAssetPurposeRequest
	if httpapi.DecodeJSON(c, &req) != nil {
		writeAssetPolicyError(c, application.ErrInvalidAssetDecision)
		return
	}
	policy, err := h.policy.SetAssetPurpose(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("assetVersionId"), req.Purpose, req.Decision, *req.ExpectedRevision)
	if err != nil {
		writeAssetPolicyError(c, err)
		return
	}
	c.JSON(http.StatusOK, policy)
}

// @Summary Read the asset version's licensing audit as the IP owner
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param assetVersionId path string true "Asset version ID"
// @Success 200 {object} AssetPolicyAuditResponse
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListAssetPolicyAudit
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/assets/{assetVersionId}/policy/audit [get]
func (h *Handler) listAssetPolicyAudit(c *gin.Context) {
	items, err := h.policy.AssetPolicyAudit(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("assetVersionId"))
	if err != nil {
		writeAssetPolicyError(c, err)
		return
	}
	c.JSON(http.StatusOK, AssetPolicyAuditResponse{Items: items})
}

// @Summary Verify a project member's current permission for one version and use
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param assetVersionId path string true "Asset version ID"
// @Param purpose query string true "Requested use" Enums(browse,production,public_browse,download,remix,publish)
// @Success 200 {object} domain.AssetAuthorization
// @Failure 400,401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioAuthorizeAsset
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/assets/{assetVersionId}/authorization [get]
func (h *Handler) authorizeAsset(c *gin.Context) {
	auth, err := h.policy.AuthorizeAsset(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("assetVersionId"), c.Query("purpose"))
	if err != nil {
		writeAssetPolicyError(c, err)
		return
	}
	c.JSON(http.StatusOK, auth)
}
