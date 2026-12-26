package moderation

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	authhttp "github.com/StephenQiu30/apelles/backend/internal/community/adapter/http/auth"
	moderationapp "github.com/StephenQiu30/apelles/backend/internal/community/application/moderation"
	notificationapp "github.com/StephenQiu30/apelles/backend/internal/community/application/notification"
	postsapp "github.com/StephenQiu30/apelles/backend/internal/community/application/posts"
	moderationdomain "github.com/StephenQiu30/apelles/backend/internal/community/domain/moderation"
	postsdomain "github.com/StephenQiu30/apelles/backend/internal/community/domain/posts"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// Handler manages moderation HTTP endpoints.
type Handler struct {
	store         moderationapp.Store
	postStore     postsapp.Store
	notifStore    notificationapp.Store
	resolver      authhttp.SessionResolver
	courseChecker authhttp.CourseAccessChecker
}

// NewHandler creates a moderation Handler wired with auth, posts, notifications, and course access verification.
func NewHandler(
	store moderationapp.Store,
	postStore postsapp.Store,
	notifStore notificationapp.Store,
	resolver authhttp.SessionResolver,
	courseChecker authhttp.CourseAccessChecker,
) *Handler {
	return &Handler{
		store:         store,
		postStore:     postStore,
		notifStore:    notifStore,
		resolver:      resolver,
		courseChecker: courseChecker,
	}
}

func (h *Handler) checkCourseAccess(ctx context.Context, courseID, userID string) (bool, error) {
	if h.courseChecker == nil {
		return false, nil
	}
	return h.courseChecker(ctx, courseID, userID)
}

// CreateReport flags a visible post or comment for moderation review.
// @Summary Report post or comment
// @Security SessionCookie
// @Tags Community
// @Accept json
// @Produce json
// @Param request body CreateReportRequest true "Report payload"
// @Success 201 {object} moderationdomain.Report
// @Failure 400,401,403,404,410 {object} authhttp.ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID communityCreateReport
// @Router /api/community/reports [post]
func (h *Handler) CreateReport(c *gin.Context) {
	actor, ok := authhttp.RequireVerified(c, h.resolver)
	if !ok {
		return
	}

	var req CreateReportRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	targetType := strings.TrimSpace(req.TargetType)
	targetID := strings.TrimSpace(req.TargetID)
	reason := strings.TrimSpace(req.Reason)
	if targetType != "post" && targetType != "comment" {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_target_type", moderationdomain.ErrInvalidTargetType.Error())
		return
	}
	if reason == "" {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_request", "reason must not be empty")
		return
	}
	if h.postStore == nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "post store unavailable")
		return
	}

	var targetPost *postsdomain.Post
	if targetType == "post" {
		p, err := h.postStore.GetPost(c.Request.Context(), targetID)
		if err != nil {
			httpapi.Fail(c, http.StatusNotFound, "target_not_found", "target post not found")
			return
		}
		if p.Status == postsdomain.StatusDeleted || p.Status == postsdomain.StatusHidden {
			httpapi.Fail(c, http.StatusGone, "target_unavailable", "target post is already unavailable")
			return
		}
		if p.Status != postsdomain.StatusPublished {
			httpapi.Fail(c, http.StatusNotFound, "target_not_found", "target post not found")
			return
		}
		targetPost = p
	} else {
		cmt, err := h.postStore.GetComment(c.Request.Context(), targetID)
		if err != nil {
			httpapi.Fail(c, http.StatusNotFound, "target_not_found", "target comment not found")
			return
		}
		if cmt.Status != postsdomain.StatusPublished {
			httpapi.Fail(c, http.StatusGone, "target_unavailable", "target comment is already unavailable")
			return
		}
		p, err := h.postStore.GetPost(c.Request.Context(), cmt.PostID)
		if err != nil || p.Status != postsdomain.StatusPublished {
			httpapi.Fail(c, http.StatusGone, "target_unavailable", "parent post is unavailable")
			return
		}
		targetPost = p
	}

	if targetPost.Scope == postsdomain.ScopeCourse {
		allowed, err := h.checkCourseAccess(c.Request.Context(), targetPost.CourseID, actor.UserID)
		if err != nil {
			httpapi.Fail(c, http.StatusServiceUnavailable, "course_access_unavailable", "course access check unavailable")
			return
		}
		if !allowed {
			httpapi.Fail(c, http.StatusForbidden, "course_access_denied", "cannot report content outside accessible courses")
			return
		}
	}

	report, err := h.store.CreateReport(c.Request.Context(), actor.UserID, targetType, targetID, reason)
	if err != nil {
		httpapi.Fail(c, http.StatusBadRequest, "report_failed", "Report failed")
		return
	}

	c.JSON(http.StatusCreated, report)
}

// ModerateReport executes an admin decision ("approved" or "rejected") on a pending report.
// Approving hides the reported content first and fails if hiding fails; upon completion both reporter and content author are notified safely.
// @Summary Review report and moderate content (Admin)
// @Description Strictly restricted to admin role. Approving a report hides target content without leaking hidden body in notifications.
// @Security SessionCookie
// @Tags Community
// @Accept json
// @Produce json
// @Param id path string true "Report ID"
// @Param request body ModerateReportRequest true "Moderation decision"
// @Success 200 {object} moderationdomain.Report
// @Failure 400,401,403,404,409 {object} authhttp.ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID communityModerateReport
// @Router /api/community/reports/{id}/review [post]
func (h *Handler) ModerateReport(c *gin.Context) {
	admin, ok := authhttp.RequireAdmin(c, h.resolver)
	if !ok {
		return
	}

	reportID := c.Param("id")
	var req ModerateReportRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	decision := moderationdomain.ReportStatus(strings.TrimSpace(req.Decision))
	if decision != moderationdomain.StatusApproved && decision != moderationdomain.StatusRejected {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_decision", moderationdomain.ErrInvalidDecision.Error())
		return
	}

	rep, err := h.store.GetReport(c.Request.Context(), reportID)
	if err != nil {
		if errors.Is(err, moderationdomain.ErrReportNotFound) {
			httpapi.Fail(c, http.StatusNotFound, "not_found", "Resource not found")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "Internal server error")
		return
	}
	if rep.Status != moderationdomain.StatusPending {
		httpapi.Fail(c, http.StatusConflict, "already_reviewed", moderationdomain.ErrReportResolved.Error())
		return
	}

	// Determine target author before hiding so we can notify the content author without leaking body.
	contentAuthorID := h.lookupContentAuthor(c.Request.Context(), rep.TargetType, rep.TargetID)

	if decision == moderationdomain.StatusApproved {
		if h.postStore == nil {
			httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "post store unavailable")
			return
		}
		var hideErr error
		switch rep.TargetType {
		case "post":
			hideErr = h.postStore.HidePost(c.Request.Context(), rep.TargetID)
		case "comment":
			hideErr = h.postStore.HideComment(c.Request.Context(), rep.TargetID)
		default:
			hideErr = moderationdomain.ErrInvalidTargetType
		}
		if hideErr != nil {
			switch {
			case errors.Is(hideErr, postsdomain.ErrPostNotFound), errors.Is(hideErr, postsdomain.ErrCommentNotFound):
				httpapi.Fail(c, http.StatusNotFound, "target_not_found", "Target not found")
			default:
				httpapi.Fail(c, http.StatusInternalServerError, "hide_failed", "Hide failed")
			}
			return
		}
	}

	resolved, err := h.store.ResolveReport(c.Request.Context(), admin.UserID, reportID, decision, req.Reason)
	if err != nil {
		switch {
		case errors.Is(err, moderationdomain.ErrReportNotFound):
			httpapi.Fail(c, http.StatusNotFound, "not_found", "Resource not found")
		case errors.Is(err, moderationdomain.ErrReportResolved):
			httpapi.Fail(c, http.StatusConflict, "already_reviewed", "Already reviewed")
		default:
			httpapi.Fail(c, http.StatusInternalServerError, "review_failed", "Review failed")
		}
		return
	}

	h.notifyModerationOutcome(c.Request.Context(), resolved, contentAuthorID)
	c.JSON(http.StatusOK, resolved)
}

func (h *Handler) lookupContentAuthor(ctx context.Context, targetType, targetID string) string {
	if h.postStore == nil {
		return ""
	}
	switch targetType {
	case "post":
		if p, err := h.postStore.GetPost(ctx, targetID); err == nil {
			return p.AuthorID
		}
	case "comment":
		if cmt, err := h.postStore.GetComment(ctx, targetID); err == nil {
			return cmt.AuthorID
		}
	}
	return ""
}

func (h *Handler) notifyModerationOutcome(ctx context.Context, rep *moderationdomain.Report, contentAuthorID string) {
	if h.notifStore == nil || rep == nil {
		return
	}

	// Never embed hidden content body or title in moderation notifications.
	reporterSummary := "您提交的举报已完成复核，暂未发现违规。"
	if rep.Status == moderationdomain.StatusApproved {
		reporterSummary = "您提交的举报已核实并处理，相关内容已被管理员隐藏。"
	}
	if _, err := h.notifStore.AppendNotification(
		ctx,
		"moderation_reporter:"+rep.ID,
		rep.ReporterID,
		"moderation",
		"举报处理结果通知",
		reporterSummary,
		rep.TargetType,
		rep.TargetID,
	); err != nil {
		slog.Warn("failed to deliver moderation notification to reporter", "reportId", rep.ID, "error", err)
	}

	if rep.Status == moderationdomain.StatusApproved && contentAuthorID != "" {
		authorSummary := "您发布的内容因违反社区规范已被管理员隐藏。"
		if _, err := h.notifStore.AppendNotification(
			ctx,
			"moderation_author:"+rep.ID,
			contentAuthorID,
			"moderation",
			"内容处置通知",
			authorSummary,
			rep.TargetType,
			rep.TargetID,
		); err != nil {
			slog.Warn("failed to deliver moderation notification to author", "reportId", rep.ID, "error", err)
		}
	}
}

// ListReports returns pending and reviewed reports for administrators in reverse chronological order.
// @Summary List content reports (Admin)
// @Security SessionCookie
// @Tags Community
// @Produce json
// @Param status query string false "Optional status filter: pending, approved, rejected"
// @Param page query int false "Page number (default 1)"
// @Param pageSize query int false "Page size (default 20, max 100)"
// @Success 200 {object} ReportListResponse
// @Failure 400,401,403 {object} authhttp.ErrorResponse
// @Failure 500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID communityListReports
// @Router /api/community/reports [get]
func (h *Handler) ListReports(c *gin.Context) {
	if _, ok := authhttp.RequireAdmin(c, h.resolver); !ok {
		return
	}

	statusFilter := strings.TrimSpace(c.Query("status"))
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	sizeParam := c.Query("pageSize")
	if sizeParam == "" {
		sizeParam = c.DefaultQuery("limit", "20")
	}
	pageSize, _ := strconv.Atoi(sizeParam)
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	items, total, err := h.store.ListReports(c.Request.Context(), statusFilter, page, pageSize)
	if err != nil {
		if errors.Is(err, moderationdomain.ErrInvalidStatusFilter) {
			httpapi.Fail(c, http.StatusBadRequest, "invalid_status", "Invalid status")
			return
		}
		httpapi.Fail(c, http.StatusInternalServerError, "list_failed", "List failed")
		return
	}

	c.JSON(http.StatusOK, ReportListResponse{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	})
}
