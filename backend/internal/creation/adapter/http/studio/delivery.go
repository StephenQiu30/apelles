package studio

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

type deliveryHandler struct{ d *application.Delivery }
type ReviewRequest struct {
	Notes   map[string]string `json:"notes,omitempty"`
	BoardID string            `json:"boardId" binding:"required"`
}
type PublishedVersion struct {
	WorkURL string `json:"workUrl" binding:"required"`
	Version string `json:"version" binding:"required"`
}

func (h *Handler) RegisterDelivery(router gin.IRouter, d *application.Delivery) {
	api := deliveryHandler{d}
	private := router.Group("/api/studio/workspaces/:workspaceId/ips/:ipId/works/:workId", h.authorize)
	private.GET("/renders", api.jobs)
	private.GET("/renders/events", h.renderEvents(d))
	private.POST("/renders", api.freeze)
	private.GET("/renders/:renderId/media", api.studioMedia)
	private.POST("/renders/:renderId/publication", api.publish)
	private.GET("/publication", api.publicationState)
	private.POST("/renders/:renderId/publication-preview", api.previewPublication)
	private.DELETE("/publication", api.withdraw)
	router.GET("/api/ips/:publicIpId", api.publicIP)
	public := router.Group("/api/works")
	public.GET("", api.list)
	public.GET("/:workId", api.detail)
	public.GET("/:workId/versions/:releaseId/media", api.publicMedia)
}
func deliveryError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domain.ErrReleaseNotFound), errors.Is(err, domain.ErrWorkNotFound):
		httpapi.Fail(c, 404, "work_unavailable", "")
	case errors.Is(err, domain.ErrPublicationRender):
		httpapi.Fail(c, 409, "publication_render_unavailable", "")
	case errors.Is(err, domain.ErrPublicationRights):
		httpapi.Fail(c, 409, "publication_rights_missing", "")
	case errors.Is(err, domain.ErrDeliveryNotReady):
		httpapi.Fail(c, 409, "review_inputs_or_permissions_missing", "")
	case errors.Is(err, domain.ErrWorkConflict):
		httpapi.Fail(c, 409, "work_version_conflict", "")
	case errors.Is(err, domain.ErrWorkInput):
		httpapi.Fail(c, 400, "invalid_work_input", "")
	case errors.Is(err, application.ErrAssetStorage), errors.Is(err, application.ErrAssetObject):
		httpapi.Fail(c, 503, "render_storage_unavailable", "")
	default:
		writeError(c, err)
	}
}

// @Summary List frozen review jobs
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Identifier"
// @Param ipId path string true "Identifier"
// @Param workId path string true "Identifier"
// @Success 200 {array} domain.RenderJob
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListRenders
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/renders [get]
func (api deliveryHandler) jobs(c *gin.Context) {
	jobs, err := api.d.Jobs(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("workId"))
	if err != nil {
		deliveryError(c, err)
		return
	}
	for i := range jobs {
		if jobs[i].Status == "queued" || jobs[i].Status == "running" {
			jobs[i].EventsURL = c.Request.URL.EscapedPath() + "/events"
		}
		if jobs[i].Status == "ready" {
			jobs[i].MediaURL = c.Request.URL.EscapedPath() + "/" + url.PathEscape(jobs[i].ID) + "/media"
		}
	}
	c.JSON(200, jobs)
}

// @Summary Approve and render this storyboard version
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Identifier"
// @Param ipId path string true "Identifier"
// @Param workId path string true "Identifier"
// @Accept json
// @Param body body ReviewRequest true "Request"
// @Success 202 {object} domain.RenderJob
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioFreezeReview
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/renders [post]
func (api deliveryHandler) freeze(c *gin.Context) {
	var req ReviewRequest
	if httpapi.DecodeJSON(c, &req) != nil {
		httpapi.Fail(c, 400, "invalid_review", "")
		return
	}
	job, err := api.d.Start(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("workId"), req.BoardID, req.Notes)
	if err != nil {
		deliveryError(c, err)
		return
	}
	c.JSON(202, job)
}

// @Summary Publish the full approved film and breakdown
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Identifier"
// @Param ipId path string true "Identifier"
// @Param workId path string true "Identifier"
// @Param renderId path string true "Identifier"
// @Accept json
// @Param body body PublishRequest true "Publication and observed state"
// @Success 201 {object} PublishedVersion
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioPublishWork
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/renders/{renderId}/publication [post]
func (api deliveryHandler) publish(c *gin.Context) {
	var req PublishRequest
	if httpapi.DecodeJSON(c, &req) != nil {
		httpapi.Fail(c, 400, "invalid_publication", "")
		return
	}
	v, err := api.d.PublishChecked(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("workId"), c.Param("renderId"), *req.ExpectedReleaseID, req.ReleaseCopy)
	if err != nil {
		deliveryError(c, err)
		return
	}
	c.JSON(201, PublishedVersion{Version: v, WorkURL: "/works/" + url.PathEscape(c.Param("workId"))})
}

// @Summary Take down this published work
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Identifier"
// @Param ipId path string true "Identifier"
// @Param workId path string true "Identifier"
// @Accept json
// @Param body body WithdrawRequest true "Observed state and take-down reason"
// @Success 204
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioWithdrawWork
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/publication [delete]
func (api deliveryHandler) withdraw(c *gin.Context) {
	var req WithdrawRequest
	if httpapi.DecodeJSON(c, &req) != nil {
		deliveryError(c, domain.ErrWorkInput)
		return
	}
	err := api.d.WithdrawRelease(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("workId"), req.ExpectedReleaseID, req.Reason)
	if err != nil {
		deliveryError(c, err)
		return
	}
	c.Status(204)
}
func publicMediaURL(p domain.Release) string {
	return "/api/works/" + url.PathEscape(p.WorkID) + "/versions/" + url.PathEscape(p.Version) + "/media"
}

// @Summary List available public films
// @Tags works
// @Produce json
// @Success 200 {array} domain.Release
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID listPublishedWorks
// @Router /api/works [get]
func (api deliveryHandler) list(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	items, err := api.d.PublicWorks(c.Request.Context())
	if err != nil {
		deliveryError(c, err)
		return
	}
	for i := range items {
		items[i].MediaURL = publicMediaURL(items[i])
	}
	c.JSON(200, items)
}

// @Summary Read a current public snapshot
// @Tags works
// @Produce json
// @Param workId path string true "Identifier"
// @Success 200 {object} domain.Release
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID getPublishedWork
// @Router /api/works/{workId} [get]
func (api deliveryHandler) detail(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	item, err := api.d.PublicWork(c.Request.Context(), c.Param("workId"))
	if err != nil {
		deliveryError(c, err)
		return
	}
	item.MediaURL = publicMediaURL(item)
	c.JSON(200, item)
}

// @Summary Play a reviewed artifact
// @Security SessionCookie
// @Tags studio
// @Produce video/mp4
// @Param workspaceId path string true "Identifier"
// @Param ipId path string true "Identifier"
// @Param workId path string true "Identifier"
// @Param renderId path string true "Identifier"
// @Success 200 {file} file
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioReadRender
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/renders/{renderId}/media [get]
func (api deliveryHandler) studioMedia(c *gin.Context) {
	ref, err := api.d.StudioArtifact(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("workId"), c.Param("renderId"))
	api.serve(c, ref, err)
}

// @Summary Stream the current permitted release
// @Tags works
// @Produce video/mp4
// @Param workId path string true "Identifier"
// @Param releaseId path string true "Identifier"
// @Success 200 {file} file
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID readPublishedMedia
// @Router /api/works/{workId}/versions/{releaseId}/media [get]
func (api deliveryHandler) publicMedia(c *gin.Context) {
	ref, err := api.d.PublicArtifact(c.Request.Context(), c.Param("workId"), c.Param("releaseId"))
	api.serve(c, ref, err)
}

// Every request, including byte ranges, checks the live publication before reading COS.
func (api deliveryHandler) serve(c *gin.Context, ref domain.AssetObject, err error) {
	c.Header("Cache-Control", "private, no-store")
	if err != nil {
		deliveryError(c, err)
		return
	}
	var span *application.ByteRange
	if c.GetHeader("If-Range") == "" {
		span, err = playbackRange(c.GetHeader("Range"), ref.Size)
		if err != nil {
			c.Header("Content-Range", "bytes */"+strconv.FormatInt(ref.Size, 10))
			c.Status(http.StatusRequestedRangeNotSatisfiable)
			return
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
	defer cancel()
	obj, partial, err := api.d.OpenPlayback(ctx, ref, span)
	if err != nil {
		deliveryError(c, err)
		return
	}
	defer obj.Body.Close()
	c.Header("Accept-Ranges", "bytes")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", "video/mp4")
	c.Header("Content-Length", strconv.FormatInt(obj.Size, 10))
	if partial {
		c.Header("Content-Range", span.ContentRange(ref.Size))
		c.Status(http.StatusPartialContent)
	}
	if _, err := io.CopyN(c.Writer, obj.Body, obj.Size); err != nil {
		// The response has already started. A truncated stream must not be
		// mistaken for a complete successful transfer.
		c.Abort()
	}
}
