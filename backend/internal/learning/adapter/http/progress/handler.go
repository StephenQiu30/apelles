package progress

import (
	"context"
	"errors"
	"net/http"

	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	authhttp "github.com/StephenQiu30/apelles/backend/internal/learning/adapter/http/auth"
	progressapp "github.com/StephenQiu30/apelles/backend/internal/learning/application/progress"
	progressdomain "github.com/StephenQiu30/apelles/backend/internal/learning/domain/progress"
	"github.com/gin-gonic/gin"
)

// ErrCourseNotFound indicates the target course or lesson does not exist.
var ErrCourseNotFound = errors.New("course or lesson not found")

// LessonCourseResolver returns the course ID owning lessonID, or ErrCourseNotFound if missing.
type LessonCourseResolver func(ctx context.Context, lessonID string) (courseID string, err error)

// CourseAccessChecker verifies whether the authenticated principal currently holds access to courseID.
// Returns (allowed, reason, err); err == ErrCourseNotFound if course does not exist.
type CourseAccessChecker func(ctx context.Context, p *authhttp.Principal, courseID string) (bool, string, error)

// Handler manages progress HTTP endpoints.
type Handler struct {
	store          progressapp.Store
	lessonResolver LessonCourseResolver
	accessChecker  CourseAccessChecker
}

// NewHandler creates a progress Handler.
func NewHandler(store progressapp.Store, lessonResolver LessonCourseResolver, accessChecker CourseAccessChecker) *Handler {
	return &Handler{
		store:          store,
		lessonResolver: lessonResolver,
		accessChecker:  accessChecker,
	}
}

func (h *Handler) checkAccess(c *gin.Context, p *authhttp.Principal, courseID string) bool {
	if h.accessChecker == nil {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Access verification unavailable")
		return false
	}
	allowed, reason, err := h.accessChecker(c.Request.Context(), p, courseID)
	if err != nil {
		if errors.Is(err, ErrCourseNotFound) {
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
			return false
		}
		httpapi.Fail(c, http.StatusServiceUnavailable, "entitlement_service_unavailable", "Failed to verify course access")
		return false
	}
	if !allowed {
		if reason == "" {
			reason = "access_denied"
		}
		httpapi.Fail(c, http.StatusForbidden, reason, "You do not have access to this course")
		return false
	}
	return true
}

// SaveProgress updates or creates study progress for a lesson.
// @Summary Save learning progress
// @Description Updates current study timestamp for a lesson with course access verification and strict optimistic version check.
// @Security SessionCookie
// @Tags Progress
// @Accept json
// @Produce json
// @Param id path string true "Lesson ID"
// @Param request body SaveProgressRequest true "Progress update payload"
// @Success 200 {object} ProgressResponse
// @Failure 400,401,403,404,413,500,503 {object} httpapi.ErrorResponse
// @Failure 409 {object} map[string]interface{}
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningSaveProgress
// @Router /api/learning/lessons/{id}/progress [put]
func (h *Handler) SaveProgress(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}

	lessonID := c.Param("id")
	var req SaveProgressRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	if h.lessonResolver != nil {
		courseID, err := h.lessonResolver(c.Request.Context(), lessonID)
		if err != nil || courseID != req.CourseID {
			httpapi.Fail(c, http.StatusNotFound, "lesson_not_found", "Lesson not found in specified course")
			return
		}
	}

	if !h.checkAccess(c, p, req.CourseID) {
		return
	}

	record, err := h.store.SaveProgress(c.Request.Context(), p.UserID, req.CourseID, lessonID, req.ContentVersion, req.PositionSeconds, req.ExpectedVersion)
	if err != nil {
		if errors.Is(err, progressdomain.ErrVersionConflict) {
			resp := gin.H{"error": "version_conflict", "message": "Progress has changed", "requestId": httpapi.RequestID(c.Request.Context())}
			if current, getErr := h.store.GetProgress(c.Request.Context(), p.UserID, lessonID); getErr == nil {
				resp["current"] = progressToResponse(current)
			}
			c.JSON(http.StatusConflict, resp)
			return
		}
		httpapi.Fail(c, http.StatusBadRequest, "invalid_progress", "Invalid progress")
		return
	}

	c.JSON(http.StatusOK, progressToResponse(record))
}

// GetProgress returns the user's latest progress in a lesson.
// @Summary Get learning progress for lesson
// @Security SessionCookie
// @Tags Progress
// @Produce json
// @Param id path string true "Lesson ID"
// @Success 200 {object} ProgressResponse
// @Failure 401,403,404,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningGetProgress
// @Router /api/learning/lessons/{id}/progress [get]
func (h *Handler) GetProgress(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}

	lessonID := c.Param("id")
	if h.lessonResolver != nil {
		courseID, err := h.lessonResolver(c.Request.Context(), lessonID)
		if err != nil {
			httpapi.Fail(c, http.StatusNotFound, "lesson_not_found", "Lesson not found")
			return
		}
		if !h.checkAccess(c, p, courseID) {
			return
		}
	}

	record, err := h.store.GetProgress(c.Request.Context(), p.UserID, lessonID)
	if err != nil {
		httpapi.Fail(c, http.StatusNotFound, "progress_not_found", "Progress not found")
		return
	}

	c.JSON(http.StatusOK, progressToResponse(record))
}

// ListCourseProgress returns all user progress records for a course.
// @Summary List learning progress for all lessons in a course
// @Security SessionCookie
// @Tags Progress
// @Produce json
// @Param id path string true "Course ID"
// @Success 200 {array} ProgressResponse
// @Failure 401,403,404,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID learningListCourseProgress
// @Router /api/learning/courses/{id}/progress [get]
func (h *Handler) ListCourseProgress(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}

	courseID := c.Param("id")
	if !h.checkAccess(c, p, courseID) {
		return
	}

	list, err := h.store.ListProgressByCourse(c.Request.Context(), p.UserID, courseID)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}

	resp := make([]ProgressResponse, 0, len(list))
	for _, item := range list {
		resp = append(resp, progressToResponse(item))
	}
	c.JSON(http.StatusOK, resp)
}

func progressToResponse(p *progressdomain.Progress) ProgressResponse {
	return ProgressResponse{
		ID:              p.ID,
		UserID:          p.UserID,
		CourseID:        p.CourseID,
		LessonID:        p.LessonID,
		ContentVersion:  p.ContentVersion,
		PositionSeconds: p.PositionSeconds,
		Version:         p.Version,
		UpdatedAt:       p.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}
