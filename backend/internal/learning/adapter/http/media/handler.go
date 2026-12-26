package media

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	authhttp "github.com/StephenQiu30/apelles/backend/internal/learning/adapter/http/auth"
	mediaapp "github.com/StephenQiu30/apelles/backend/internal/learning/application/media"
	mediadomain "github.com/StephenQiu30/apelles/backend/internal/learning/domain/media"
	"github.com/gin-gonic/gin"
)

// LessonContext holds authoritative course and lesson metadata from courses.Store.
type LessonContext struct {
	LessonID         string
	CourseID         string
	OwnerID          string
	IsFree           bool
	IsTrial          bool
	ProductionState  string
	DeliveryState    string
	PublishedVersion int
	MediaVersionID   string
}

// LessonResolver resolves authoritative lesson and course state by lessonID.
type LessonResolver func(ctx context.Context, lessonID string) (*LessonContext, error)

// CourseAccessChecker verifies whether an authenticated principal holds current playback access to a course.
type CourseAccessChecker func(ctx context.Context, p *authhttp.Principal, courseID string) (bool, string, error)

// LessonMediaSyncer updates the lesson's mediaVersionId in courses.Store upon publication.
type LessonMediaSyncer func(ctx context.Context, lessonID, mediaVersionID string) error

// Handler handles media-related HTTP endpoints.
type Handler struct {
	store          mediaapp.Store
	lessonResolver LessonResolver
	accessChecker  CourseAccessChecker
	mediaSyncer    LessonMediaSyncer
	signingSecret  string
}

// NewHandler creates a new media Handler.
func NewHandler(store mediaapp.Store, resolver LessonResolver, checker CourseAccessChecker, syncer LessonMediaSyncer, signingSecret string) *Handler {
	return &Handler{
		store:          store,
		lessonResolver: resolver,
		accessChecker:  checker,
		mediaSyncer:    syncer,
		signingSecret:  signingSecret,
	}
}

// CreateUpload initiates a controlled media upload session.
// @Summary Initiate direct video upload
// @Description Creates a short-lived direct upload slot enforcing MP4, <=2GiB, max 2 concurrent uploads (course owner or admin).
// @Security SessionCookie
// @Tags Media
// @Accept json
// @Produce json
// @Param id path string true "Lesson ID"
// @Param request body CreateUploadRequest true "Upload metadata"
// @Success 201 {object} UploadSessionResponse
// @Failure 400,401,403,404,413,429,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningCreateUpload
// @Router /api/learning/lessons/{id}/uploads [post]
func (h *Handler) CreateUpload(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}

	lessonID := c.Param("id")
	var req CreateUploadRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	if h.lessonResolver != nil {
		lctx, err := h.lessonResolver(c.Request.Context(), lessonID)
		if err != nil || lctx == nil || lctx.CourseID != req.CourseID {
			httpapi.Fail(c, http.StatusNotFound, "lesson_not_found", "Lesson not found in specified course")
			return
		}
		if !p.IsAdmin() && lctx.OwnerID != p.UserID {
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "You do not own this course")
			return
		}
	}

	session, err := h.store.CreateUpload(c.Request.Context(), p.UserID, req.CourseID, lessonID, req.FileName, req.DeclaredBytes)
	if err != nil {
		switch {
		case errors.Is(err, mediadomain.ErrFileTooLarge):
			httpapi.Fail(c, http.StatusRequestEntityTooLarge, "file_too_large", "File too large")
		case errors.Is(err, mediadomain.ErrMaxConcurrentUploads):
			httpapi.Fail(c, http.StatusTooManyRequests, "max_concurrent_uploads", "Too many concurrent uploads")
		case errors.Is(err, mediadomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "Permission denied")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "invalid_upload", "Invalid upload")
		}
		return
	}

	c.JSON(http.StatusCreated, sessionToResponse(session))
}

// CompleteUpload verifies uploaded media and creates a ready/failed media version.
// @Summary Complete media upload and trigger validation/packaging
// @Description Validates MP4, H.264, duration <=120m, long side <=1920, short side <=1080, fps <=30 (session owner or admin).
// @Security SessionCookie
// @Tags Media
// @Accept json
// @Produce json
// @Param id path string true "Upload ID"
// @Param request body CompleteUploadRequest true "Probed media data"
// @Success 200 {object} MediaVersionResponse
// @Failure 400,401,403,404,409,410,413,500,503 {object} httpapi.ErrorResponse
// @Failure 422 {object} MediaVersionResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningCompleteUpload
// @Router /api/learning/uploads/{id}/completion [post]
func (h *Handler) CompleteUpload(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}

	uploadID := c.Param("id")
	var req CompleteUploadRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	meta := mediadomain.MediaMetadata{
		Container:       req.Container,
		Codec:           req.Codec,
		DurationSeconds: req.DurationSeconds,
		Width:           req.Width,
		Height:          req.Height,
		FPS:             req.FPS,
		ActualBytes:     req.ActualBytes,
	}

	version, err := h.store.CompleteUpload(c.Request.Context(), uploadID, p.UserID, p.IsAdmin(), req.IdempotencyKey, meta)
	if err != nil {
		switch {
		case errors.Is(err, mediadomain.ErrUploadNotFound):
			httpapi.Fail(c, http.StatusNotFound, "upload_not_found", "Upload not found")
		case errors.Is(err, mediadomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "Permission denied")
		case errors.Is(err, mediadomain.ErrUploadExpired), errors.Is(err, mediadomain.ErrUploadCancelled):
			httpapi.Fail(c, http.StatusGone, "upload_unavailable", "Upload unavailable")
		case errors.Is(err, mediadomain.ErrIdempotencyConflict):
			httpapi.Fail(c, http.StatusConflict, "idempotency_conflict", "Request key already used for another operation")
		default:
			if version != nil {
				c.JSON(http.StatusUnprocessableEntity, versionToResponse(version))
				return
			}
			httpapi.Fail(c, http.StatusBadRequest, "validation_failed", "Invalid input")
		}
		return
	}

	c.JSON(http.StatusOK, versionToResponse(version))
}

// GetUpload returns the current state of an upload session.
// @Summary Get upload session status
// @Security SessionCookie
// @Tags Media
// @Produce json
// @Param id path string true "Upload ID"
// @Success 200 {object} UploadSessionResponse
// @Failure 401,403,404,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningGetUpload
// @Router /api/learning/uploads/{id} [get]
func (h *Handler) GetUpload(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}

	uploadID := c.Param("id")
	session, err := h.store.GetUpload(c.Request.Context(), uploadID)
	if err != nil {
		httpapi.Fail(c, http.StatusNotFound, "upload_not_found", "Upload not found")
		return
	}
	if !p.IsAdmin() && session.InstructorID != p.UserID {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "You do not own this upload session")
		return
	}
	c.JSON(http.StatusOK, sessionToResponse(session))
}

// CancelUpload aborts an active upload session.
// @Summary Cancel active upload session
// @Security SessionCookie
// @Tags Media
// @Produce json
// @Param id path string true "Upload ID"
// @Success 204
// @Failure 401,403,404,409,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningCancelUpload
// @Router /api/learning/uploads/{id} [delete]
func (h *Handler) CancelUpload(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}

	uploadID := c.Param("id")
	if err := h.store.CancelUpload(c.Request.Context(), uploadID, p.UserID, p.IsAdmin()); err != nil {
		switch {
		case errors.Is(err, mediadomain.ErrUploadNotFound):
			httpapi.Fail(c, http.StatusNotFound, "upload_not_found", "Upload not found")
		case errors.Is(err, mediadomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "Permission denied")
		case errors.Is(err, mediadomain.ErrUploadCompleted):
			httpapi.Fail(c, http.StatusConflict, "upload_completed", "Upload already completed")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "cancel_failed", "Cancel failed")
		}
		return
	}
	c.Status(http.StatusNoContent)
}

// PublishLessonMedia binds a ready media version to a lesson.
// @Summary Publish ready media to lesson
// @Description Explicitly switches the lesson's published media version and updates the lesson record (course owner or admin).
// @Security SessionCookie
// @Tags Media
// @Accept json
// @Produce json
// @Param id path string true "Lesson ID"
// @Param request body PublishMediaRequest true "Media Version"
// @Success 200 {object} PublishMediaResponse
// @Failure 400,401,403,404,409,413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningPublishLessonMedia
// @Router /api/learning/lessons/{id}/media-publication [post]
func (h *Handler) PublishLessonMedia(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}

	lessonID := c.Param("id")
	var req PublishMediaRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	if h.lessonResolver != nil {
		lctx, err := h.lessonResolver(c.Request.Context(), lessonID)
		if err != nil || lctx == nil {
			httpapi.Fail(c, http.StatusNotFound, "lesson_not_found", "Lesson not found")
			return
		}
		if !p.IsAdmin() && lctx.OwnerID != p.UserID {
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "You do not own this course")
			return
		}
	}

	if err := h.store.PublishLessonMedia(c.Request.Context(), lessonID, req.MediaVersionID, p.UserID, p.IsAdmin()); err != nil {
		switch {
		case errors.Is(err, mediadomain.ErrMediaVersionNotFound):
			httpapi.Fail(c, http.StatusNotFound, "media_version_not_found", "Media version not found")
		case errors.Is(err, mediadomain.ErrMediaNotReady), errors.Is(err, mediadomain.ErrLessonMismatch):
			httpapi.Fail(c, http.StatusConflict, "media_publish_conflict", "Media version changed")
		case errors.Is(err, mediadomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "Permission denied")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "publish_failed", "Publish failed")
		}
		return
	}

	if h.mediaSyncer != nil {
		if err := h.mediaSyncer(c.Request.Context(), lessonID, req.MediaVersionID); err != nil {
			httpapi.Fail(c, http.StatusInternalServerError, "lesson_sync_failed", "Failed to update lesson media reference")
			return
		}
	}

	c.JSON(http.StatusOK, PublishMediaResponse{
		Status:         "published",
		LessonID:       lessonID,
		MediaVersionID: req.MediaVersionID,
	})
}

// RetryMediaJob retries a failed asynchronous transcoding job.
// @Summary Retry failed media processing job
// @Security SessionCookie
// @Tags Media
// @Produce json
// @Param id path string true "Job ID"
// @Success 200 {object} MediaJobResponse
// @Failure 400,401,403,404,409,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningRetryMediaJob
// @Router /api/learning/media-jobs/{id}/retries [post]
func (h *Handler) RetryMediaJob(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}

	jobID := c.Param("id")
	job, err := h.store.RetryMediaJob(c.Request.Context(), jobID, p.UserID, p.IsAdmin())
	if err != nil {
		switch {
		case errors.Is(err, mediadomain.ErrMediaJobNotFound):
			httpapi.Fail(c, http.StatusNotFound, "media_job_not_found", "Media job not found")
		case errors.Is(err, mediadomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "Permission denied")
		case errors.Is(err, mediadomain.ErrJobNotRetryable):
			httpapi.Fail(c, http.StatusConflict, "job_not_retryable", "This job cannot be retried")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "retry_failed", "Retry failed")
		}
		return
	}

	c.JSON(http.StatusOK, MediaJobResponse{
		ID:             job.ID,
		UploadID:       job.UploadID,
		MediaVersionID: job.MediaVersionID,
		Status:         job.Status,
		RetryCount:     job.RetryCount,
		ErrorMessage:   job.ErrorMessage,
		UpdatedAt:      job.UpdatedAt,
	})
}

// AuthorizePlayback issues a short-lived HMAC-SHA256 signed playback token for authorized users.
// @Summary Authorize HLS playback
// @Description Verifies authoritative lesson/course state, server-side trial eligibility, and user entitlement before issuing a short-lived signed HLS playback token.
// @Tags Media
// @Accept json
// @Produce json
// @Param id path string true "Lesson ID"
// @Param request body AuthorizePlaybackRequest true "Playback Request"
// @Success 200 {object} PlaybackAuthorizationResponse
// @Failure 400,401,403,404,409,413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningAuthorizePlayback
// @Router /api/learning/lessons/{id}/playback-authorizations [post]
func (h *Handler) AuthorizePlayback(c *gin.Context) {
	lessonID := c.Param("id")
	var req AuthorizePlaybackRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	if h.lessonResolver == nil {
		httpapi.Fail(c, http.StatusInternalServerError, "configuration_error", "Lesson resolver not configured")
		return
	}

	lctx, err := h.lessonResolver(c.Request.Context(), lessonID)
	if err != nil || lctx == nil || lctx.CourseID != req.CourseID {
		httpapi.Fail(c, http.StatusNotFound, "lesson_not_found", "Lesson not found")
		return
	}

	p, authErr := authhttp.FromContext(c)
	if errors.Is(authErr, authhttp.ErrAccountSuspended) || (p != nil && !p.IsActive()) {
		httpapi.Fail(c, http.StatusForbidden, "account_suspended", "Account has been suspended")
		return
	}

	if lctx.DeliveryState == "withdrawn" {
		httpapi.Fail(c, http.StatusForbidden, "course_withdrawn", "Course has been withdrawn from delivery")
		return
	}
	if lctx.DeliveryState != "available" {
		httpapi.Fail(c, http.StatusForbidden, "course_unavailable", "Course content is temporarily unavailable")
		return
	}

	isOwnerOrAdmin := p != nil && p.IsActive() && (p.IsAdmin() || lctx.OwnerID == p.UserID)
	isPublished := lctx.ProductionState == "approved" && lctx.PublishedVersion > 0
	if !isPublished && !isOwnerOrAdmin {
		httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course is not published")
		return
	}

	// Authoritative access check: NEVER trust client req.Purpose == "trial"; use server-side lctx.IsTrial.
	tokenPurpose := "playback"
	tokenUserID := "guest"
	if p != nil && p.UserID != "" {
		tokenUserID = p.UserID
	}

	if lctx.IsTrial {
		tokenPurpose = "trial"
	} else {
		if errors.Is(authErr, authhttp.ErrAuthUnavailable) {
			httpapi.Fail(c, http.StatusServiceUnavailable, "auth_unavailable", "Authentication service temporarily unavailable")
			return
		}
		if p == nil || p.UserID == "" {
			if req.Purpose == "trial" {
				httpapi.Fail(c, http.StatusForbidden, "trial_not_allowed", "This lesson is not available for trial playback")
				return
			}
			httpapi.Fail(c, http.StatusUnauthorized, "unauthorized", "Authentication required for non-trial playback")
			return
		}
		if !isOwnerOrAdmin {
			if h.accessChecker == nil {
				httpapi.Fail(c, http.StatusForbidden, "forbidden", "Access denied: playback not entitled")
				return
			}
			allowed, reason, checkErr := h.accessChecker(c.Request.Context(), p, lctx.CourseID)
			if checkErr != nil {
				httpapi.Fail(c, http.StatusServiceUnavailable, "entitlement_service_unavailable", "Failed to verify course entitlement")
				return
			}
			if !allowed {
				if reason == "" {
					reason = "access_denied"
				}
				httpapi.Fail(c, http.StatusForbidden, reason, "Access denied: playback not entitled")
				return
			}
		}
	}

	// Fetch published media version for this lesson.
	mediaVer, err := h.store.GetLessonMediaVersion(c.Request.Context(), lessonID)
	if err != nil && lctx.MediaVersionID != "" {
		mediaVer, err = h.store.GetMediaVersion(c.Request.Context(), lctx.MediaVersionID)
	}
	if err != nil {
		httpapi.Fail(c, http.StatusNotFound, "media_not_found", "Lesson media version not found or not published")
		return
	}
	if mediaVer.Status != mediadomain.MediaReady {
		httpapi.Fail(c, http.StatusConflict, "media_not_ready", "Media is not ready for playback")
		return
	}

	if h.signingSecret == "" {
		httpapi.Fail(c, http.StatusServiceUnavailable, "playback_signing_unavailable", "")
		return
	}
	expiresAt := time.Now().UTC().Add(mediadomain.PlaybackTokenTTL)
	token, err := mediaapp.SignPlaybackToken(mediadomain.PlaybackTokenClaims{
		MediaVersionID: mediaVer.ID,
		CourseID:       lctx.CourseID,
		LessonID:       lessonID,
		UserID:         tokenUserID,
		Purpose:        tokenPurpose,
		ExpiresAt:      expiresAt.Unix(),
	}, h.signingSecret)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "token_signing_failed", "Failed to issue playback token")
		return
	}

	c.JSON(http.StatusOK, PlaybackAuthorizationResponse{
		MediaVersionID: mediaVer.ID,
		PlaybackURL:    fmt.Sprintf("%s?token=%s", mediaVer.PlaybackURL, token),
		HLSQualities:   mediaVer.HLSQualities,
		ExpiresAt:      expiresAt,
		Token:          token,
	})
}

func sessionToResponse(s *mediadomain.UploadSession) UploadSessionResponse {
	return UploadSessionResponse{
		ID:                 s.ID,
		InstructorID:       s.InstructorID,
		CourseID:           s.CourseID,
		LessonID:           s.LessonID,
		FileName:           s.FileName,
		DeclaredBytes:      s.DeclaredBytes,
		ActualBytes:        s.ActualBytes,
		Status:             string(s.Status),
		SourceVersion:      s.SourceVersion,
		ExpiresAt:          s.ExpiresAt,
		UploadInstructions: s.UploadInstructions,
		MediaVersionID:     s.MediaVersionID,
	}
}

func versionToResponse(v *mediadomain.MediaVersion) MediaVersionResponse {
	return MediaVersionResponse{
		ID:              v.ID,
		UploadID:        v.UploadID,
		LessonID:        v.LessonID,
		Status:          string(v.Status),
		DurationSeconds: v.DurationSeconds,
		Width:           v.Width,
		Height:          v.Height,
		FPS:             v.FPS,
		Format:          v.Format,
		PlaybackURL:     v.PlaybackURL,
		HLSQualities:    v.HLSQualities,
		FailureReason:   v.FailureReason,
		CreatedAt:       v.CreatedAt,
	}
}
