package interaction

import (
	"context"
	"errors"
	"net/http"
	"strings"

	authhttp "github.com/StephenQiu30/apelles/backend/internal/community/adapter/http/auth"
	interactionapp "github.com/StephenQiu30/apelles/backend/internal/community/application/interaction"
	postsapp "github.com/StephenQiu30/apelles/backend/internal/community/application/posts"
	interactiondomain "github.com/StephenQiu30/apelles/backend/internal/community/domain/interaction"
	postsdomain "github.com/StephenQiu30/apelles/backend/internal/community/domain/posts"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// Handler manages interaction HTTP endpoints.
type Handler struct {
	store         interactionapp.Store
	postStore     postsapp.Store
	resolver      authhttp.SessionResolver
	courseChecker authhttp.CourseAccessChecker
}

// NewHandler creates an interaction Handler with trusted auth and target validation.
func NewHandler(
	store interactionapp.Store,
	postStore postsapp.Store,
	resolver authhttp.SessionResolver,
	courseChecker authhttp.CourseAccessChecker,
) *Handler {
	return &Handler{
		store:         store,
		postStore:     postStore,
		resolver:      resolver,
		courseChecker: courseChecker,
	}
}

func (h *Handler) verifyCourseAccess(ctx context.Context, courseID, userID string) (bool, error) {
	if h.courseChecker == nil {
		return false, nil
	}
	return h.courseChecker(ctx, courseID, userID)
}

func (h *Handler) validateTargetAccess(c *gin.Context, userID, targetType, targetID string) bool {
	if h.postStore == nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "post store unavailable")
		return false
	}

	var post *postsdomain.Post
	switch targetType {
	case "post":
		p, err := h.postStore.GetPost(c.Request.Context(), targetID)
		if err != nil {
			httpapi.Fail(c, http.StatusNotFound, "target_not_found", "target post not found")
			return false
		}
		if p.Status == postsdomain.StatusDeleted {
			httpapi.Fail(c, http.StatusGone, "target_deleted", "作者已删除，无法互动")
			return false
		}
		if p.Status == postsdomain.StatusHidden {
			httpapi.Fail(c, http.StatusGone, "target_hidden", "内容已隐藏，无法互动")
			return false
		}
		if p.Status != postsdomain.StatusPublished {
			httpapi.Fail(c, http.StatusNotFound, "target_not_found", "target post unavailable")
			return false
		}
		post = p
	case "comment":
		cmt, err := h.postStore.GetComment(c.Request.Context(), targetID)
		if err != nil {
			httpapi.Fail(c, http.StatusNotFound, "target_not_found", "target comment not found")
			return false
		}
		if cmt.Status == postsdomain.StatusDeleted || cmt.Status == postsdomain.StatusHidden || cmt.Status != postsdomain.StatusPublished {
			httpapi.Fail(c, http.StatusGone, "target_unavailable", "target comment is no longer available")
			return false
		}
		p, err := h.postStore.GetPost(c.Request.Context(), cmt.PostID)
		if err != nil || p.Status != postsdomain.StatusPublished {
			httpapi.Fail(c, http.StatusGone, "target_unavailable", "parent post is no longer available")
			return false
		}
		post = p
	default:
		httpapi.Fail(c, http.StatusBadRequest, "invalid_target_type", interactiondomain.ErrInvalidTargetType.Error())
		return false
	}

	if post.Scope == postsdomain.ScopeCourse {
		if userID == "" {
			httpapi.Fail(c, http.StatusForbidden, "course_access_denied", "current course access is required")
			return false
		}
		allowed, err := h.verifyCourseAccess(c.Request.Context(), post.CourseID, userID)
		if err != nil {
			httpapi.Fail(c, http.StatusServiceUnavailable, "course_access_unavailable", "course access check unavailable")
			return false
		}
		if !allowed {
			httpapi.Fail(c, http.StatusForbidden, "course_access_denied", "current course access is required")
			return false
		}
	}
	return true
}

// SetReaction sets or toggles mutually exclusive like/dislike feedback on a post or comment.
// @Summary Set or toggle like/dislike reaction
// @Security SessionCookie
// @Tags Community
// @Accept json
// @Produce json
// @Param request body SetReactionRequest true "Reaction payload"
// @Success 200 {object} interactiondomain.ReactionSummary
// @Failure 400,401,403,404,410 {object} authhttp.ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID communitySetReaction
// @Router /api/community/reactions [put]
func (h *Handler) SetReaction(c *gin.Context) {
	actor, ok := authhttp.RequireVerified(c, h.resolver)
	if !ok {
		return
	}

	var req SetReactionRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	targetType := strings.TrimSpace(req.TargetType)
	targetID := strings.TrimSpace(req.TargetID)
	val := interactiondomain.ReactionValue(strings.TrimSpace(req.Value))

	if targetType != "post" && targetType != "comment" {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_target_type", interactiondomain.ErrInvalidTargetType.Error())
		return
	}
	if !interactiondomain.IsValidReactionValue(val) {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_reaction_value", interactiondomain.ErrInvalidReactionValue.Error())
		return
	}

	if !h.validateTargetAccess(c, actor.UserID, targetType, targetID) {
		return
	}

	summary, err := h.store.SetReaction(c.Request.Context(), actor.UserID, targetType, targetID, val)
	if err != nil {
		httpapi.Fail(c, http.StatusBadRequest, "reaction_failed", "Reaction failed")
		return
	}

	c.JSON(http.StatusOK, summary)
}

// GetReaction returns reaction counts and the viewer's reaction state for an accessible target.
// @Summary Get reaction summary for target
// @Description Guests can see counts for public posts. Comment reactions require a session.
// @Tags Community
// @Produce json
// @Param targetType query string true "Target type: post or comment"
// @Param targetId query string true "Target ID"
// @Success 200 {object} interactiondomain.ReactionSummary
// @Failure 400,401,403,404,410 {object} authhttp.ErrorResponse
// @Failure 500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID communityGetReaction
// @Router /api/community/reactions [get]
func (h *Handler) GetReaction(c *gin.Context) {
	targetType := strings.TrimSpace(c.Query("targetType"))
	targetID := strings.TrimSpace(c.Query("targetId"))
	if targetType != "post" && targetType != "comment" {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_target_type", interactiondomain.ErrInvalidTargetType.Error())
		return
	}
	if targetID == "" {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_request", "targetId is required")
		return
	}

	actor, authErr := authhttp.OptionalActor(c, h.resolver)
	if authErr != nil {
		if errors.Is(authErr, authhttp.ErrAccountSuspended) {
			authhttp.WriteAuthError(c, authErr)
			return
		}
		actor = nil
	}
	viewerID := ""
	if actor != nil {
		viewerID = actor.UserID
	}

	// Comments are protected behind login; guests may only inspect public global post reaction counts.
	if targetType == "comment" && viewerID == "" {
		httpapi.Fail(c, http.StatusUnauthorized, "unauthorized", "authentication required to inspect comment reactions")
		return
	}

	if !h.validateTargetAccess(c, viewerID, targetType, targetID) {
		return
	}

	summary, err := h.store.GetReaction(c.Request.Context(), viewerID, targetType, targetID)
	if err != nil {
		httpapi.Fail(c, http.StatusBadRequest, "reaction_failed", "Reaction failed")
		return
	}

	c.JSON(http.StatusOK, summary)
}

// SetFavorite bookmarks or unbookmarks an accessible post. Comments and non-post targets are rejected.
// @Summary Bookmark or unbookmark a post
// @Security SessionCookie
// @Tags Community
// @Accept json
// @Produce json
// @Param request body SetFavoriteRequest true "Favorite payload"
// @Success 200 {object} FavoriteResponse
// @Failure 400,401,403,404,410 {object} authhttp.ErrorResponse
// @Failure 413,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID communitySetFavorite
// @Router /api/community/favorites [put]
func (h *Handler) SetFavorite(c *gin.Context) {
	actor, ok := authhttp.RequireVerified(c, h.resolver)
	if !ok {
		return
	}

	var req SetFavoriteRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	targetType := strings.TrimSpace(req.TargetType)
	if targetType != "" && targetType != "post" {
		httpapi.Fail(c, http.StatusBadRequest, "favorite_post_only", interactiondomain.ErrFavoritePostOnly.Error())
		return
	}

	postID := strings.TrimSpace(req.PostID)
	if postID == "" {
		postID = strings.TrimSpace(req.TargetID)
	}
	if postID == "" {
		httpapi.Fail(c, http.StatusBadRequest, "invalid_request", "postId is required")
		return
	}

	if h.postStore == nil {
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "post store unavailable")
		return
	}

	// Reject comment IDs explicitly with ErrFavoritePostOnly.
	if _, err := h.postStore.GetComment(c.Request.Context(), postID); err == nil {
		httpapi.Fail(c, http.StatusBadRequest, "favorite_post_only", interactiondomain.ErrFavoritePostOnly.Error())
		return
	}

	post, err := h.postStore.GetPost(c.Request.Context(), postID)
	if err != nil {
		httpapi.Fail(c, http.StatusNotFound, "post_not_found", "post not found")
		return
	}

	if req.Saved {
		if post.Status == postsdomain.StatusDeleted {
			httpapi.Fail(c, http.StatusGone, "post_deleted", "作者已删除，无法收藏")
			return
		}
		if post.Status == postsdomain.StatusHidden {
			httpapi.Fail(c, http.StatusGone, "post_hidden", "内容已隐藏，无法收藏")
			return
		}
		if post.Status != postsdomain.StatusPublished {
			httpapi.Fail(c, http.StatusNotFound, "post_not_found", "post unavailable")
			return
		}
		if post.Scope == postsdomain.ScopeCourse {
			allowed, err := h.verifyCourseAccess(c.Request.Context(), post.CourseID, actor.UserID)
			if err != nil {
				httpapi.Fail(c, http.StatusServiceUnavailable, "course_access_unavailable", "course access check unavailable")
				return
			}
			if !allowed {
				httpapi.Fail(c, http.StatusForbidden, "course_access_denied", "current course access is required to bookmark course discussions")
				return
			}
		}
	}

	saved, err := h.store.SetFavorite(c.Request.Context(), actor.UserID, postID, req.Saved)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "favorite_failed", "Favorite failed")
		return
	}

	c.JSON(http.StatusOK, FavoriteResponse{
		PostID: postID,
		Saved:  saved,
	})
}

// GetFavoriteStatus checks whether the current authenticated user has bookmarked a post.
// @Summary Check if current user bookmarked a post
// @Security SessionCookie
// @Tags Community
// @Produce json
// @Param postId path string true "Post ID"
// @Success 200 {object} FavoriteResponse
// @Failure 401,403 {object} authhttp.ErrorResponse
// @Failure 500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID communityGetFavoriteStatus
// @Router /api/community/favorites/{postId} [get]
func (h *Handler) GetFavoriteStatus(c *gin.Context) {
	actor, ok := authhttp.RequireAuthenticated(c, h.resolver)
	if !ok {
		return
	}

	postID := strings.TrimSpace(c.Param("postId"))
	saved, err := h.store.IsFavorited(c.Request.Context(), actor.UserID, postID)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "favorite_failed", "Favorite failed")
		return
	}

	c.JSON(http.StatusOK, FavoriteResponse{
		PostID: postID,
		Saved:  saved,
	})
}

// ListMyFavorites returns the current user's bookmarked post IDs.
// @Summary List current user bookmarked post IDs
// @Security SessionCookie
// @Tags Community
// @Produce json
// @Success 200 {array} string
// @Failure 401,403 {object} authhttp.ErrorResponse
// @Failure 500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID communityListMyFavorites
// @Router /api/community/me/favorites [get]
func (h *Handler) ListMyFavorites(c *gin.Context) {
	actor, ok := authhttp.RequireAuthenticated(c, h.resolver)
	if !ok {
		return
	}

	postIDs, err := h.store.ListUserFavorites(c.Request.Context(), actor.UserID)
	if err != nil {
		httpapi.Fail(c, http.StatusInternalServerError, "favorite_failed", "Favorite failed")
		return
	}

	c.JSON(http.StatusOK, postIDs)
}
