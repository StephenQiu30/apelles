package studio

import (
	"errors"
	"mime"
	"net/http"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/gin-gonic/gin"
)

// AssetList contains the versions visible to the requesting member.
type AssetList struct {
	Items []domain.AssetVersion `json:"items" binding:"required"`
}

func (h *Handler) registerAssetRoutes(workspace *gin.RouterGroup) {
	ip := workspace.Group("/ips/:ipId")
	ip.POST("/asset-uploads", h.beginAssetUpload)
	ip.POST("/asset-uploads/:uploadId/register", h.registerAsset)
	ip.GET("/assets", h.listAssets)
	ip.GET("/assets/:assetVersionId", h.getAsset)
	ip.GET("/assets/:assetVersionId/content", h.readAssetContent)
}

func assetError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, application.ErrAssetInput):
		c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{Error: "invalid_asset"})
	case errors.Is(err, application.ErrAssetObject):
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, ErrorResponse{Error: "asset_object_mismatch"})
	case errors.Is(err, application.ErrAssetConflict):
		c.AbortWithStatusJSON(http.StatusConflict, ErrorResponse{Error: "asset_already_registered"})
	case errors.Is(err, application.ErrAssetStorage):
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, ErrorResponse{Error: "asset_storage_unavailable"})
	default:
		writeError(c, err)
	}
}

// @Summary Begin an upload for one file
// @ID studioBeginAssetUpload
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param body body domain.AssetFile true "File declaration"
// @Success 201 {object} application.UploadTicket
// @Failure 400,401,403,503 {object} ErrorResponse
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/asset-uploads [post]
func (h *Handler) beginAssetUpload(c *gin.Context) {
	var file domain.AssetFile
	if c.ShouldBindJSON(&file) != nil {
		assetError(c, application.ErrAssetInput)
		return
	}
	ticket, err := h.assets.BeginAssetUpload(c.Request.Context(), workspaceActor(c), c.Param("ipId"), file)
	if err != nil {
		assetError(c, err)
		return
	}
	c.JSON(http.StatusCreated, ticket)
}

// @Summary Register an uploaded file as an immutable asset version
// @ID studioRegisterAsset
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param uploadId path string true "Upload ID"
// @Param body body domain.AssetRights true "Source and permitted scope"
// @Success 201 {object} domain.AssetVersion
// @Failure 400,401,403,409,422,503 {object} ErrorResponse
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/asset-uploads/{uploadId}/register [post]
func (h *Handler) registerAsset(c *gin.Context) {
	var rights domain.AssetRights
	if c.ShouldBindJSON(&rights) != nil {
		assetError(c, application.ErrAssetInput)
		return
	}
	version, err := h.assets.RegisterAsset(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("uploadId"), rights)
	if err != nil {
		assetError(c, err)
		return
	}
	c.JSON(http.StatusCreated, version)
}

// @Summary List visible asset versions
// @ID studioListAssets
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Success 200 {object} AssetList
// @Failure 401,403,503 {object} ErrorResponse
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/assets [get]
func (h *Handler) listAssets(c *gin.Context) {
	items, err := h.assets.ListAssets(c.Request.Context(), workspaceActor(c), c.Param("ipId"))
	if err != nil {
		assetError(c, err)
		return
	}
	c.JSON(http.StatusOK, AssetList{Items: items})
}

// @Summary Read registered asset metadata
// @ID studioGetAsset
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param assetVersionId path string true "Asset version ID"
// @Success 200 {object} domain.AssetVersion
// @Failure 401,403,503 {object} ErrorResponse
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/assets/{assetVersionId} [get]
func (h *Handler) getAsset(c *gin.Context) {
	item, err := h.assets.GetAsset(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("assetVersionId"))
	if err != nil {
		assetError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

// @Summary Preview or download the exact file after checking its current permission
// @ID studioReadAssetContent
// @Tags studio
// @Produce application/octet-stream
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param assetVersionId path string true "Asset version ID"
// @Param purpose query string false "Requested use" Enums(browse,download) default(browse)
// @Success 200 {file} file
// @Failure 400,401,403,422,503 {object} ErrorResponse
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/assets/{assetVersionId}/content [get]
func (h *Handler) readAssetContent(c *gin.Context) {
	purpose := c.DefaultQuery("purpose", "browse")
	ref, body, err := h.assets.Read(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("assetVersionId"), purpose)
	if err != nil {
		assetError(c, err)
		return
	}
	defer body.Close()
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	if purpose == "download" {
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": ref.Title}))
	}
	c.DataFromReader(http.StatusOK, ref.Size, ref.ContentType, body, nil)
}
