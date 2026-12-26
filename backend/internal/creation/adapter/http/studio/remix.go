package studio

import (
	"errors"
	"net/url"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

type RemixDraftRequest struct {
	Revision  int    `json:"revision" binding:"min=0"`
	ReleaseID string `json:"releaseId" binding:"required,max=80"`
	AssetID   string `json:"assetId" binding:"required,max=80"`
	Title     string `json:"title" binding:"required,max=160"`
	Body      string `json:"body" binding:"required,max=12000"`
	Credit    string `json:"credit" binding:"required,max=240"`
}
type SubmitDraftRequest struct {
	Revision int `json:"revision" binding:"required,min=1"`
}
type ReviewRemixRequest struct {
	Status   string `json:"status" binding:"required" enums:"returned,approved,published"`
	Feedback string `json:"feedback" binding:"max=2000"`
}
type remixHandler struct {
	repo     application.Remixes
	media    *application.Delivery
	sessions identity.SessionResolver
}

func (h *Handler) RegisterRemix(router gin.IRouter, repo application.Remixes, media *application.Delivery, sessions identity.SessionResolver) {
	r := remixHandler{repo, media, sessions}
	root := router.Group("/api/works/:workId/remix", func(c *gin.Context) { c.Header("Cache-Control", "private, no-store"); c.Next() })
	root.GET("/brief", r.brief)
	root.GET("/entries", r.public)
	private := root.Group("", r.author)
	private.GET("/draft", r.desk)
	private.PUT("/draft", r.save)
	private.POST("/submissions", r.submit)
	private.GET("/sources/:releaseId/:assetId", r.source)
	review := router.Group("/api/studio/workspaces/:workspaceId/ips/:ipId/works/:workId/remix-submissions", h.authorize)
	review.GET("", r.queue)
	review.POST("/:submissionId/review", r.review)
}
func (r remixHandler) author(c *gin.Context) {
	actor, err := r.sessions.FromRequest(c.Request)
	if err != nil {
		writeError(c, err)
		return
	}
	if !actor.EmailVerified {
		writeError(c, domain.ErrMembershipNotFound)
		return
	}
	c.Set("remixAuthor", actor.ID)
	c.Next()
}
func remixError(c *gin.Context, err error) {
	if errors.Is(err, domain.ErrDeliveryNotReady) {
		httpapi.Fail(c, 409, "remix_asset_permission_changed", "")
		return
	}
	deliveryError(c, err)
}

// @Summary Read the current remix rules and permitted materials
// @Tags works
// @Produce json
// @Param workId path string true "Identifier"
// @Success 200 {object} domain.RemixBrief
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID getRemixBrief
// @Router /api/works/{workId}/remix/brief [get]
func (r remixHandler) brief(c *gin.Context) {
	b, err := r.repo.RemixBrief(c.Request.Context(), c.Param("workId"))
	if err != nil {
		remixError(c, err)
		return
	}
	for i := range b.Assets {
		b.Assets[i].ContentURL = "/api/works/" + url.PathEscape(c.Param("workId")) + "/remix/sources/" + url.PathEscape(b.Version) + "/" + url.PathEscape(b.Assets[i].ID)
	}
	c.JSON(200, b)
}

// @Summary Read my draft and submission history
// @Security SessionCookie
// @Tags works
// @Produce json
// @Param workId path string true "Identifier"
// @Success 200 {object} domain.RemixDesk
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID getMyRemix
// @Router /api/works/{workId}/remix/draft [get]
func (r remixHandler) desk(c *gin.Context) {
	d, err := r.repo.RemixDesk(c.Request.Context(), c.GetString("remixAuthor"), c.Param("workId"))
	if err != nil {
		remixError(c, err)
		return
	}
	c.JSON(200, d)
}

// @Summary Save a private storyboard draft
// @Security SessionCookie
// @Tags works
// @Produce json
// @Param workId path string true "Identifier"
// @Accept json
// @Param body body RemixDraftRequest true "Request"
// @Success 200 {object} domain.RemixDraft
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID saveMyRemix
// @Router /api/works/{workId}/remix/draft [put]
func (r remixHandler) save(c *gin.Context) {
	var q RemixDraftRequest
	if httpapi.DecodeJSON(c, &q) != nil {
		httpapi.Fail(c, 400, "invalid_remix", "")
		return
	}
	d, err := r.repo.SaveRemix(c.Request.Context(), c.GetString("remixAuthor"), c.Param("workId"), domain.RemixDraft{Revision: q.Revision, ReleaseID: q.ReleaseID, AssetID: q.AssetID, Title: q.Title, Body: q.Body, Credit: q.Credit})
	if err != nil {
		remixError(c, err)
		return
	}
	c.JSON(200, d)
}

// @Summary Submit the saved draft revision
// @Security SessionCookie
// @Tags works
// @Produce json
// @Param workId path string true "Identifier"
// @Accept json
// @Param body body SubmitDraftRequest true "Request"
// @Success 204
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID submitMyRemix
// @Router /api/works/{workId}/remix/submissions [post]
func (r remixHandler) submit(c *gin.Context) {
	var q SubmitDraftRequest
	if httpapi.DecodeJSON(c, &q) != nil {
		httpapi.Fail(c, 400, "invalid_remix", "")
		return
	}
	if err := r.repo.SubmitRemix(c.Request.Context(), c.GetString("remixAuthor"), c.Param("workId"), q.Revision); err != nil {
		remixError(c, err)
		return
	}
	c.Status(204)
}

// @Summary List submitted versions for this work
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Identifier"
// @Param ipId path string true "Identifier"
// @Param workId path string true "Identifier"
// @Success 200 {array} domain.RemixSubmission
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListRemixes
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/remix-submissions [get]
func (r remixHandler) queue(c *gin.Context) {
	items, err := r.repo.ReviewList(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("workId"))
	if err != nil {
		remixError(c, err)
		return
	}
	c.JSON(200, items)
}

// @Summary Review or publish a fixed submission
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Identifier"
// @Param ipId path string true "Identifier"
// @Param workId path string true "Identifier"
// @Param submissionId path string true "Identifier"
// @Accept json
// @Param body body ReviewRemixRequest true "Request"
// @Success 204
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioReviewRemix
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/remix-submissions/{submissionId}/review [post]
func (r remixHandler) review(c *gin.Context) {
	var q ReviewRemixRequest
	if httpapi.DecodeJSON(c, &q) != nil {
		httpapi.Fail(c, 400, "invalid_remix", "")
		return
	}
	err := r.repo.ReviewRemix(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("workId"), c.Param("submissionId"), q.Status, q.Feedback)
	if err != nil {
		remixError(c, err)
		return
	}
	c.Status(204)
}

// @Summary List published remixes with credits
// @Tags works
// @Produce json
// @Param workId path string true "Identifier"
// @Success 200 {array} domain.PublicRemix
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID listPublishedRemixes
// @Router /api/works/{workId}/remix/entries [get]
func (r remixHandler) public(c *gin.Context) {
	items, err := r.repo.PublicRemixes(c.Request.Context(), c.Param("workId"))
	if err != nil {
		remixError(c, err)
		return
	}
	c.JSON(200, items)
}

// @Summary Read a licensed remix source
// @Security SessionCookie
// @Tags works
// @Produce application/octet-stream
// @Param workId path string true "Identifier"
// @Param releaseId path string true "Identifier"
// @Param assetId path string true "Identifier"
// @Success 200 {file} file
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID readRemixSource
// @Router /api/works/{workId}/remix/sources/{releaseId}/{assetId} [get]
func (r remixHandler) source(c *gin.Context) {
	o, err := r.repo.RemixObject(c.Request.Context(), c.Param("workId"), c.Param("releaseId"), c.Param("assetId"))
	if err != nil {
		remixError(c, err)
		return
	}
	obj, err := r.media.OpenRemix(c.Request.Context(), o)
	if err != nil {
		remixError(c, err)
		return
	}
	defer obj.Body.Close()
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.DataFromReader(200, obj.Size, obj.ContentType, obj.Body, nil)
}
