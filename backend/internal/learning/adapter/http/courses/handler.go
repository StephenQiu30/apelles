package courses

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	authhttp "github.com/StephenQiu30/apelles/backend/internal/learning/adapter/http/auth"
	coursesapp "github.com/StephenQiu30/apelles/backend/internal/learning/application/courses"
	coursesdomain "github.com/StephenQiu30/apelles/backend/internal/learning/domain/courses"
	"github.com/gin-gonic/gin"
)

// Handler handles course endpoints.
type Handler struct {
	store coursesapp.Store

	entitlements    coursesapp.EntitlementClient
	progressSummary coursesapp.ProgressSummaryProvider
}

// NewHandler initializes a courses Handler.
func NewHandler(store coursesapp.Store, entitlements coursesapp.EntitlementClient, progressSummary coursesapp.ProgressSummaryProvider) *Handler {
	return &Handler{
		store: store,

		entitlements:    entitlements,
		progressSummary: progressSummary,
	}
}

func parsePageParams(c *gin.Context) (page, pageSize int) {
	page, _ = strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	rawSize := c.Query("pageSize")
	if rawSize == "" {
		rawSize = c.DefaultQuery("limit", "20")
	}
	pageSize, _ = strconv.Atoi(rawSize)
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func (h *Handler) requireCourseOwnerOrAdmin(c *gin.Context, courseID string) (*authhttp.Principal, *coursesdomain.Course, bool) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return nil, nil, false
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return nil, nil, false
	}
	course, err := h.store.GetCourse(c.Request.Context(), courseID)
	if err != nil {
		if errors.Is(err, coursesdomain.ErrCourseNotFound) {
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
			return nil, nil, false
		}
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Failed to load course")
		return nil, nil, false
	}
	if !p.IsAdmin() && course.OwnerID != p.UserID {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "You do not own this course")
		return nil, nil, false
	}
	return p, course, true
}

func (h *Handler) requireAdmin(c *gin.Context) (*authhttp.Principal, bool) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return nil, false
	}
	if !p.IsAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Admin privileges required")
		return nil, false
	}
	return p, true
}

// ListCourses godoc
// @Summary List published courses
// @Description Returns paginated courses approved for public listing with keyword search and category filtering.
// @Tags courses
// @Produce json
// @Param q query string false "Search keyword (title or description)"
// @Param category query string false "Category filter (e.g. engineering, ai, product, design, general)"
// @Param page query int false "Page number"
// @Param pageSize query int false "Page size"
// @Success 200 {object} CourseListResponse
// @Failure 500 {object} ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses [get]
// @ID learningListCourses
func (h *Handler) ListCourses(c *gin.Context) {
	page, pageSize := parsePageParams(c)
	items, total, err := h.store.ListCourses(c.Request.Context(), coursesdomain.ListFilter{
		PublishedOnly: true,
		Query:         c.Query("q"),
		Category:      c.Query("category"),
		Page:          page,
		PageSize:      pageSize,
	})
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Failed to list courses")
		return
	}

	responses := make([]CourseResponse, 0, len(items))
	for _, item := range items {
		responses = append(responses, toSanitizedCourseResponse(item, false))
	}

	c.JSON(http.StatusOK, CourseListResponse{
		Courses:  responses,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	})
}

// ListManageCourses godoc
// @Summary List courses for management
// @Description Returns paginated courses owned by the instructor, or all courses for administrators.
// @Security SessionCookie
// @Tags courses
// @Produce json
// @Param state query string false "State filter (draft, pending_review, approved, rejected, closed, withdrawn)"
// @Param q query string false "Search keyword"
// @Param category query string false "Category filter"
// @Param page query int false "Page number"
// @Param pageSize query int false "Page size"
// @Success 200 {object} CourseListResponse
// @Failure 401,403,500 {object} ErrorResponse
// @Failure 503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/manage/courses [get]
// @ID learningListManageCourses
func (h *Handler) ListManageCourses(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}

	page, pageSize := parsePageParams(c)
	filter := coursesdomain.ListFilter{
		PublishedOnly: false,
		Query:         c.Query("q"),
		Category:      c.Query("category"),
		State:         c.Query("state"),
		Page:          page,
		PageSize:      pageSize,
	}
	if !p.IsAdmin() {
		filter.OwnerID = p.UserID
	}

	items, total, err := h.store.ListCourses(c.Request.Context(), filter)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Failed to list managed courses")
		return
	}

	responses := make([]CourseResponse, 0, len(items))
	for _, item := range items {
		responses = append(responses, toSanitizedCourseResponse(item, true))
	}

	c.JSON(http.StatusOK, CourseListResponse{
		Courses:  responses,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	})
}

// GetCourse godoc
// @Summary Get course details
// @Description Retrieves details of a course by ID. Draft/withdrawn courses are hidden from unauthorized callers, and non-trial lesson content is withheld unless the caller has course access.
// @Tags courses
// @Produce json
// @Param id path string true "Course ID"
// @Success 200 {object} CourseResponse
// @Failure 404 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id} [get]
// @ID learningGetCourse
func (h *Handler) GetCourse(c *gin.Context) {
	courseID := c.Param("id")
	course, err := h.store.GetCourse(c.Request.Context(), courseID)
	if err != nil {
		httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
		return
	}

	p, _ := authhttp.FromContext(c)
	isActiveUser := p != nil && p.IsActive()
	isOwnerOrAdmin := isActiveUser && (p.IsAdmin() || course.OwnerID == p.UserID)

	isPublished := course.ProductionState == "approved" && course.PublishedVersion > 0
	isWithdrawn := course.DeliveryState == "withdrawn"
	if (!isPublished || isWithdrawn) && !isOwnerOrAdmin {
		httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
		return
	}

	hasAccess := isOwnerOrAdmin
	if !hasAccess && isActiveUser && !isWithdrawn {
		allowed, _, checkErr := coursesapp.CheckUserCourseAccess(c.Request.Context(), h.store, h.entitlements, p.UserID, p.Roles, course, "playback")
		if checkErr == nil && allowed {
			hasAccess = true
		}
	}

	c.JSON(http.StatusOK, toSanitizedCourseResponse(course, hasAccess))
}

// CreateCourse godoc
// @Summary Create a draft course
// @Description Initiates a new course draft (instructor or admin only).
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param body body CreateCourseRequest true "Course creation payload"
// @Success 200 {object} CourseMutationResponse
// @Failure 400,401,403 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses [post]
// @ID learningCreateCourse
func (h *Handler) CreateCourse(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}

	var req CreateCourseRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	course, err := h.store.CreateCourse(
		c.Request.Context(),
		p.UserID,
		p.DisplayName(),
		strings.TrimSpace(req.Title),
		req.Description,
		req.CoverURL,
		req.Category,
		req.IsFree,
	)
	if err != nil {
		if errors.Is(err, coursesdomain.ErrInvalidCategory) {
			httpapi.Fail(c, http.StatusBadRequest, "invalid_category", "Invalid category")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "create_failed", "Failed to create course")
		return
	}

	c.JSON(http.StatusOK, CourseMutationResponse{
		CourseID: course.ID,
		State:    course.ProductionState,
		Version:  course.Version,
	})
}

// UpdateCourse godoc
// @Summary Update course details
// @Description Modifies an existing course with ownership and version checking (course owner or admin).
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param body body UpdateCourseRequest true "Update payload"
// @Success 200 {object} CourseMutationResponse
// @Failure 400,401,403,404,409 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id} [patch]
// @ID learningUpdateCourse
func (h *Handler) UpdateCourse(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}
	courseID := c.Param("id")

	var req UpdateCourseRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	course, err := h.store.UpdateCourse(
		c.Request.Context(),
		courseID,
		p.UserID,
		p.IsAdmin(),
		strings.TrimSpace(req.Title),
		req.Description,
		req.CoverURL,
		req.Category,
		req.IsFree,
		req.ExpectedVersion,
	)
	if err != nil {
		switch {
		case errors.Is(err, coursesdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, "version_conflict", "Course has been modified elsewhere")
		case errors.Is(err, coursesdomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "You do not own this course")
		case errors.Is(err, coursesdomain.ErrCourseNotFound):
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
		case errors.Is(err, coursesdomain.ErrInvalidCategory):
			httpapi.Fail(c, http.StatusBadRequest, "invalid_category", "Invalid category")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "update_failed", "Update failed")
		}
		return
	}

	c.JSON(http.StatusOK, CourseMutationResponse{
		CourseID: course.ID,
		State:    course.ProductionState,
		Version:  course.Version,
	})
}

// DeleteCourse godoc
// @Summary Delete an unpublished course
// @Description Permanently deletes an unpublished draft course with ownership and version check.
// @Security SessionCookie
// @Tags courses
// @Produce json
// @Param id path string true "Course ID"
// @Param expectedVersion query int true "Expected version"
// @Success 204 "No Content"
// @Failure 400,401,403,404,409 {object} ErrorResponse
// @Failure 500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id} [delete]
// @ID learningDeleteCourse
func (h *Handler) DeleteCourse(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}
	courseID := c.Param("id")
	expectedVersionStr := c.Query("expectedVersion")
	version, err := strconv.Atoi(expectedVersionStr)
	if err != nil {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_version", "expectedVersion query parameter must be an integer")
		return
	}

	if err := h.store.DeleteCourse(c.Request.Context(), courseID, p.UserID, p.IsAdmin(), version); err != nil {
		switch {
		case errors.Is(err, coursesdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, "version_conflict", "Version conflict")
		case errors.Is(err, coursesdomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "Permission denied")
		case errors.Is(err, coursesdomain.ErrCourseNotFound):
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
		case errors.Is(err, coursesdomain.ErrCoursePublished):
			httpapi.Fail(c, http.StatusConflict, "course_published", "Course already published")
		default:
			httpapi.Fail(c, http.StatusConflict, "delete_failed", "Delete failed")
		}
		return
	}

	c.Status(http.StatusNoContent)
}

// SubmitCourse godoc
// @Summary Submit course for review
// @Description Submits a draft or rejected course for administrator review and publication.
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param body body SubmitCourseRequest true "Submission payload"
// @Success 200 {object} CourseMutationResponse
// @Failure 400,401,403,404,409 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/submissions [post]
// @ID learningSubmitCourse
func (h *Handler) SubmitCourse(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}
	if !p.IsInstructorOrAdmin() {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Instructor or admin role required")
		return
	}
	courseID := c.Param("id")

	var req SubmitCourseRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	course, err := h.store.SubmitCourse(c.Request.Context(), courseID, p.UserID, p.IsAdmin(), req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, coursesdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, "version_conflict", "Version conflict")
		case errors.Is(err, coursesdomain.ErrInvalidState):
			httpapi.Fail(c, http.StatusConflict, "invalid_state", "Only draft or rejected courses can be submitted for review")
		case errors.Is(err, coursesdomain.ErrPermissionDenied):
			httpapi.Fail(c, http.StatusForbidden, "forbidden", "Permission denied")
		case errors.Is(err, coursesdomain.ErrCourseNotFound):
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "submit_failed", "Submit failed")
		}
		return
	}

	c.JSON(http.StatusOK, CourseMutationResponse{
		CourseID: course.ID,
		State:    course.ProductionState,
		Version:  course.Version,
	})
}

// ReviewCourse godoc
// @Summary Review course submission
// @Description Approves or rejects a pending_review course (admin only).
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param body body ReviewCourseRequest true "Review decision payload"
// @Success 200 {object} CourseMutationResponse
// @Failure 400,401,403,404,409 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/reviews [post]
// @ID learningReviewCourse
func (h *Handler) ReviewCourse(c *gin.Context) {
	if _, ok := h.requireAdmin(c); !ok {
		return
	}
	courseID := c.Param("id")

	var req ReviewCourseRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}
	if req.Decision != "approved" && req.Decision != "rejected" {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_decision", "decision must be approved or rejected")
		return
	}

	course, err := h.store.ReviewCourse(c.Request.Context(), courseID, req.Decision, req.Reason, req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, coursesdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, "version_conflict", "Version conflict")
		case errors.Is(err, coursesdomain.ErrInvalidState):
			httpapi.Fail(c, http.StatusConflict, "invalid_state", "Only courses in pending_review state can be reviewed")
		case errors.Is(err, coursesdomain.ErrCourseNotFound):
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "review_failed", "Review failed")
		}
		return
	}

	c.JSON(http.StatusOK, CourseMutationResponse{
		CourseID: course.ID,
		State:    course.ProductionState,
		Version:  course.Version,
	})
}

// CloseSales godoc
// @Summary Close course sales
// @Description Halts new purchases of a course while preserving access for enrolled students (admin only).
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param body body CloseSalesRequest true "Sales closure payload"
// @Success 200 {object} CourseMutationResponse
// @Failure 400,401,403,404,409 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/sales-closure [post]
// @ID learningCloseSales
func (h *Handler) CloseSales(c *gin.Context) {
	p, ok := h.requireAdmin(c)
	if !ok {
		return
	}
	courseID := c.Param("id")

	var req CloseSalesRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	course, err := h.store.CloseSales(c.Request.Context(), courseID, p.UserID, req.Reason, req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, coursesdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, "version_conflict", "Version conflict")
		case errors.Is(err, coursesdomain.ErrCourseNotFound):
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "operation_failed", "Operation failed")
		}
		return
	}

	c.JSON(http.StatusOK, CourseMutationResponse{
		CourseID: course.ID,
		State:    course.SaleState,
		Version:  course.Version,
	})
}

// WithdrawCourse godoc
// @Summary Withdraw course delivery
// @Description Withdraws a course completely from delivery for compliance reasons (admin only).
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param body body WithdrawCourseRequest true "Withdrawal payload"
// @Success 200 {object} CourseMutationResponse
// @Failure 400,401,403,404,409 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/withdrawals [post]
// @ID learningWithdrawCourse
func (h *Handler) WithdrawCourse(c *gin.Context) {
	p, ok := h.requireAdmin(c)
	if !ok {
		return
	}
	courseID := c.Param("id")

	var req WithdrawCourseRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	course, err := h.store.WithdrawCourse(c.Request.Context(), courseID, p.UserID, req.Reason, req.ExpectedVersion)
	if err != nil {
		switch {
		case errors.Is(err, coursesdomain.ErrVersionConflict):
			httpapi.Fail(c, http.StatusConflict, "version_conflict", "Version conflict")
		case errors.Is(err, coursesdomain.ErrCourseNotFound):
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "operation_failed", "Operation failed")
		}
		return
	}

	c.JSON(http.StatusOK, CourseMutationResponse{
		CourseID: course.ID,
		State:    course.DeliveryState,
		Version:  course.Version,
	})
}

// AddSection godoc
// @Summary Add a section to course
// @Description Adds a chapter section to the course curriculum (course owner or admin).
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param body body AddSectionRequest true "Section payload"
// @Success 200 {object} Section
// @Failure 400,401,403,404 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/sections [post]
// @ID learningAddSection
func (h *Handler) AddSection(c *gin.Context) {
	courseID := c.Param("id")
	if _, _, ok := h.requireCourseOwnerOrAdmin(c, courseID); !ok {
		return
	}

	var req AddSectionRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	sec, err := h.store.AddSection(c.Request.Context(), courseID, strings.TrimSpace(req.Title), req.SortOrder)
	if err != nil {
		if errors.Is(err, coursesdomain.ErrCourseNotFound) {
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "section_create_failed", "Section create failed")
		return
	}

	c.JSON(http.StatusOK, sec)
}

// UpdateSection godoc
// @Summary Update a section in course
// @Description Updates a chapter section's title or sort order (course owner or admin).
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param sectionId path string true "Section ID"
// @Param body body UpdateSectionRequest true "Section update payload"
// @Success 200 {object} Section
// @Failure 400,401,403,404 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/sections/{sectionId} [patch]
// @ID learningUpdateSection
func (h *Handler) UpdateSection(c *gin.Context) {
	courseID := c.Param("id")
	sectionID := c.Param("sectionId")
	if _, _, ok := h.requireCourseOwnerOrAdmin(c, courseID); !ok {
		return
	}

	var req UpdateSectionRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	sec, err := h.store.UpdateSection(c.Request.Context(), courseID, sectionID, req.Title, req.SortOrder)
	if err != nil {
		if errors.Is(err, coursesdomain.ErrCourseNotFound) || errors.Is(err, coursesdomain.ErrSectionNotFound) {
			httpapi.Fail(c, http.StatusNotFound, "section_not_found", "Section not found")
			return
		}
		httpapi.Fail(c, http.StatusBadRequest, "section_update_failed", "Section update failed")
		return
	}

	c.JSON(http.StatusOK, sec)
}

// DeleteSection godoc
// @Summary Delete a section from course
// @Description Deletes a chapter section and its lessons from the course (course owner or admin).
// @Security SessionCookie
// @Tags courses
// @Produce json
// @Param id path string true "Course ID"
// @Param sectionId path string true "Section ID"
// @Success 204 "No Content"
// @Failure 401,403,404 {object} ErrorResponse
// @Failure 500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/sections/{sectionId} [delete]
// @ID learningDeleteSection
func (h *Handler) DeleteSection(c *gin.Context) {
	courseID := c.Param("id")
	sectionID := c.Param("sectionId")
	if _, _, ok := h.requireCourseOwnerOrAdmin(c, courseID); !ok {
		return
	}

	if err := h.store.DeleteSection(c.Request.Context(), courseID, sectionID); err != nil {
		if errors.Is(err, coursesdomain.ErrCourseNotFound) || errors.Is(err, coursesdomain.ErrSectionNotFound) {
			httpapi.Fail(c, http.StatusNotFound, "section_not_found", "Section not found")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "section_delete_failed", "Section delete failed")
		return
	}

	c.Status(http.StatusNoContent)
}

// AddLesson godoc
// @Summary Add a lesson to course section
// @Description Adds an article or video lesson to a specified course section (course owner or admin).
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param body body AddLessonRequest true "Lesson payload"
// @Success 200 {object} Lesson
// @Failure 400,401,403,404 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/lessons [post]
// @ID learningAddLesson
func (h *Handler) AddLesson(c *gin.Context) {
	courseID := c.Param("id")
	if _, _, ok := h.requireCourseOwnerOrAdmin(c, courseID); !ok {
		return
	}

	var req AddLessonRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	lsn, err := h.store.AddLesson(c.Request.Context(), courseID, req.SectionID, strings.TrimSpace(req.Title), req.Type, req.IsTrial, req.Content, req.MediaVersionID, req.SortOrder)
	if err != nil {
		switch {
		case errors.Is(err, coursesdomain.ErrCourseNotFound), errors.Is(err, coursesdomain.ErrSectionNotFound):
			httpapi.Fail(c, http.StatusNotFound, "not_found", "Resource not found")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "lesson_creation_failed", "Lesson creation failed")
		}
		return
	}

	c.JSON(http.StatusOK, lsn)
}

// UpdateLesson godoc
// @Summary Update a lesson in course
// @Description Updates a lesson's metadata, content, trial flag, or ordering (course owner or admin).
// @Security SessionCookie
// @Tags courses
// @Accept json
// @Produce json
// @Param id path string true "Course ID"
// @Param lessonId path string true "Lesson ID"
// @Param body body UpdateLessonRequest true "Lesson update payload"
// @Success 200 {object} Lesson
// @Failure 400,401,403,404 {object} ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/lessons/{lessonId} [patch]
// @ID learningUpdateLesson
func (h *Handler) UpdateLesson(c *gin.Context) {
	courseID := c.Param("id")
	lessonID := c.Param("lessonId")
	if _, _, ok := h.requireCourseOwnerOrAdmin(c, courseID); !ok {
		return
	}

	var req UpdateLessonRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	lsn, err := h.store.UpdateLesson(c.Request.Context(), courseID, lessonID, coursesdomain.LessonPatch{
		SectionID:      req.SectionID,
		Title:          req.Title,
		Type:           req.Type,
		IsTrial:        req.IsTrial,
		Content:        req.Content,
		MediaVersionID: req.MediaVersionID,
		SortOrder:      req.SortOrder,
	})
	if err != nil {
		switch {
		case errors.Is(err, coursesdomain.ErrCourseNotFound), errors.Is(err, coursesdomain.ErrSectionNotFound), errors.Is(err, coursesdomain.ErrLessonNotFound):
			httpapi.Fail(c, http.StatusNotFound, "not_found", "Resource not found")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "lesson_update_failed", "Lesson update failed")
		}
		return
	}

	c.JSON(http.StatusOK, lsn)
}

// DeleteLesson godoc
// @Summary Delete a lesson from course
// @Description Deletes a lesson from a course (course owner or admin).
// @Security SessionCookie
// @Tags courses
// @Produce json
// @Param id path string true "Course ID"
// @Param lessonId path string true "Lesson ID"
// @Success 204 "No Content"
// @Failure 401,403,404 {object} ErrorResponse
// @Failure 500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/lessons/{lessonId} [delete]
// @ID learningDeleteLesson
func (h *Handler) DeleteLesson(c *gin.Context) {
	courseID := c.Param("id")
	lessonID := c.Param("lessonId")
	if _, _, ok := h.requireCourseOwnerOrAdmin(c, courseID); !ok {
		return
	}

	if err := h.store.DeleteLesson(c.Request.Context(), courseID, lessonID); err != nil {
		if errors.Is(err, coursesdomain.ErrCourseNotFound) || errors.Is(err, coursesdomain.ErrLessonNotFound) {
			httpapi.Fail(c, http.StatusNotFound, "lesson_not_found", "Lesson not found")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "lesson_delete_failed", "Lesson delete failed")
		return
	}

	c.Status(http.StatusNoContent)
}

// JoinFreeCourse godoc
// @Summary Join a free course
// @Description Enrolls authenticated user in a published free course.
// @Security SessionCookie
// @Tags courses
// @Produce json
// @Param id path string true "Course ID"
// @Success 200 {object} Enrollment
// @Failure 400,401,403,404,409 {object} ErrorResponse
// @Failure 500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/courses/{id}/enrollments [post]
// @ID learningJoinFreeCourse
func (h *Handler) JoinFreeCourse(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}

	courseID := c.Param("id")
	enr, err := h.store.EnrollUser(c.Request.Context(), p.UserID, courseID, "free")
	if err != nil {
		switch {
		case errors.Is(err, coursesdomain.ErrCourseNotFound), errors.Is(err, coursesdomain.ErrCourseUnpublished):
			httpapi.Fail(c, http.StatusNotFound, "course_not_found", "Course not found")
		case errors.Is(err, coursesdomain.ErrCourseWithdrawn):
			httpapi.Fail(c, http.StatusConflict, "course_withdrawn", "Course has been withdrawn")
		case errors.Is(err, coursesdomain.ErrAlreadyEnrolled):
			httpapi.Fail(c, http.StatusConflict, "already_enrolled", "Already enrolled")
		default:
			httpapi.Fail(c, http.StatusBadRequest, "enroll_failed", "Enroll failed")
		}
		return
	}

	c.JSON(http.StatusOK, enr)
}

// ListMyCourses godoc
// @Summary List current user enrolled and purchased courses
// @Description Merges local free enrollments and commerce purchased entitlements with learning progress summaries.
// @Security SessionCookie
// @Tags courses
// @Produce json
// @Success 200 {array} MyCourseResponse
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/learning/me/courses [get]
// @ID learningListMyCourses
func (h *Handler) ListMyCourses(c *gin.Context) {
	p, ok := authhttp.RequirePrincipal(c)
	if !ok {
		return
	}

	enrollments, err := h.store.ListUserEnrollments(c.Request.Context(), p.UserID)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Failed to load enrollments")
		return
	}

	courseTypes := make(map[string]string, len(enrollments))
	var courseOrder []string
	for _, e := range enrollments {
		if _, exists := courseTypes[e.CourseID]; !exists {
			courseOrder = append(courseOrder, e.CourseID)
		}
		courseTypes[e.CourseID] = e.Type
	}

	if h.entitlements != nil {
		purchasedIDs, err := h.entitlements.ListActiveCourseIDs(c.Request.Context(), p.UserID)
		if err != nil {
			httpapi.Fail(c, http.StatusServiceUnavailable, "entitlement_service_unavailable", "Failed to load purchased entitlements")
			return
		}
		for _, courseID := range purchasedIDs {
			if _, exists := courseTypes[courseID]; !exists {
				courseOrder = append(courseOrder, courseID)
			}
			courseTypes[courseID] = "purchased"
		}
	}

	responses := make([]MyCourseResponse, 0, len(courseOrder))
	for _, cid := range courseOrder {
		course, err := h.store.GetCourse(c.Request.Context(), cid)
		if err != nil {
			continue
		}
		hasContentAccess := course.DeliveryState != "withdrawn"
		summary := coursesapp.CourseProgressSummary{TotalLessonCount: course.LessonCount}
		if h.progressSummary != nil {
			if s, err := h.progressSummary(c.Request.Context(), p.UserID, course); err == nil {
				summary = s
			}
		}
		responses = append(responses, MyCourseResponse{
			CourseResponse:  toSanitizedCourseResponse(course, hasContentAccess),
			EnrollmentType:  courseTypes[cid],
			ProgressSummary: summary,
		})
	}

	sort.SliceStable(responses, func(i, j int) bool {
		ti := responses[i].ProgressSummary.LastStudiedAt
		tj := responses[j].ProgressSummary.LastStudiedAt
		if ti != nil && tj != nil && !ti.Equal(*tj) {
			return ti.After(*tj)
		}
		if ti != nil && tj == nil {
			return true
		}
		if ti == nil && tj != nil {
			return false
		}
		if !responses[i].UpdatedAt.Equal(responses[j].UpdatedAt) {
			return responses[i].UpdatedAt.After(responses[j].UpdatedAt)
		}
		return responses[i].ID > responses[j].ID
	})

	c.JSON(http.StatusOK, responses)
}

func toSanitizedCourseResponse(c *coursesdomain.Course, includeProtectedContent bool) CourseResponse {
	sections := make([]coursesdomain.Section, len(c.Sections))
	lessonCount := 0
	for i, sec := range c.Sections {
		secCopy := sec
		lessons := make([]coursesdomain.Lesson, len(sec.Lessons))
		for j, l := range sec.Lessons {
			lCopy := l
			if !includeProtectedContent && !lCopy.IsTrial {
				lCopy.Content = ""
			}
			lessons[j] = lCopy
		}
		secCopy.Lessons = lessons
		sections[i] = secCopy
		lessonCount += len(lessons)
	}
	if c.LessonCount > lessonCount {
		lessonCount = c.LessonCount
	}
	return CourseResponse{
		ID:                 c.ID,
		OwnerID:            c.OwnerID,
		AuthorNickname:     c.AuthorNickname,
		Title:              c.Title,
		Description:        c.Description,
		CoverURL:           c.CoverURL,
		Category:           c.Category,
		IsFree:             c.IsFree,
		ProductionState:    c.ProductionState,
		SaleState:          c.SaleState,
		DeliveryState:      c.DeliveryState,
		ReviewReason:       c.ReviewReason,
		LessonCount:        lessonCount,
		PublishedVersion:   c.PublishedVersion,
		Version:            c.Version,
		FirstDeliverableAt: c.FirstDeliverableAt,
		Sections:           sections,
		CreatedAt:          c.CreatedAt,
		UpdatedAt:          c.UpdatedAt,
	}
}
