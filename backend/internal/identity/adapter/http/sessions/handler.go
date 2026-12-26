package sessions

import (
	"errors"
	"net/http"

	accountshttp "github.com/StephenQiu30/apelles/backend/internal/identity/adapter/http/accounts"
	"github.com/StephenQiu30/apelles/backend/internal/identity/adapter/http/auth"
	accountsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/accounts"
	sessionsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/sessions"
	accountsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/accounts"
	sessionsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/sessions"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// Options configures cookie security and rate limiting for session endpoints.
type Options struct {
	CookieSecure bool
	AuthLimiter  *accountshttp.RateLimiter
}

// Handler handles session endpoints.
type Handler struct {
	sessions     sessionsapp.Store
	accounts     accountsapp.Store
	cookieSecure bool
	authLimiter  *accountshttp.RateLimiter
}

// NewHandler initializes a session HTTP Handler with default options.
func NewHandler(sessions sessionsapp.Store, accounts accountsapp.Store) *Handler {
	return NewHandlerWithOptions(sessions, accounts, Options{})
}

// NewHandlerWithOptions initializes a session HTTP Handler with explicit options.
func NewHandlerWithOptions(sessions sessionsapp.Store, accounts accountsapp.Store, opts Options) *Handler {
	return &Handler{
		sessions:     sessions,
		accounts:     accounts,
		cookieSecure: opts.CookieSecure,
		authLimiter:  opts.AuthLimiter,
	}
}

func (h *Handler) setSessionCookie(c *gin.Context, rawToken string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     sessionsapp.SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func toCurrentUserResponse(acc *accountsdomain.Account) CurrentUserResponse {
	return CurrentUserResponse{
		ID:            acc.ID,
		UserID:        acc.ID,
		Email:         acc.Email,
		Nickname:      acc.Nickname,
		EmailVerified: acc.EmailVerified,
		Status:        acc.Status,
		AccountStatus: acc.Status,
		Roles:         acc.Roles,
		Version:       acc.Version,
	}
}

// Login godoc
// @Summary User login
// @Description Authenticates email and password, returning user profile and setting session cookie.
// @Tags sessions
// @Accept json
// @Produce json
// @Param body body LoginRequest true "Login credentials"
// @Success 200 {object} CurrentUserResponse
// @Failure 400,401,403,413,429,500,503 {object} httpapi.ErrorResponse
// @Header 429 {integer} Retry-After "Seconds before retry"
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/identity/sessions [post]
// @ID identityLogin
func (h *Handler) Login(c *gin.Context) {
	if allowed, retryAfter := h.authLimiter.Allow("login:" + c.ClientIP()); !allowed {
		httpapi.RateLimited(c, retryAfter)
		return
	}

	var req LoginRequest
	if !httpapi.BindJSON(c, &req) {
		return
	}

	acc, err := accountsapp.Authenticate(c.Request.Context(), h.accounts, req.Email, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, accountsdomain.ErrAccountSuspended):
			httpapi.Fail(c, http.StatusForbidden, "account_suspended", "Account has been suspended")
		case errors.Is(err, accountsdomain.ErrInvalidPassword):
			httpapi.Fail(c, http.StatusUnauthorized, "invalid_credentials", "Incorrect email or password")
		default:
			httpapi.Fail(c, http.StatusServiceUnavailable, "identity_unavailable", "Login temporarily unavailable")
		}
		return
	}

	rawToken, _, err := h.sessions.CreateSession(c.Request.Context(), acc.ID, acc.Version, sessionsapp.DefaultSessionTTL)
	if errors.Is(err, sessionsdomain.ErrInvalidSession) {
		httpapi.Fail(c, http.StatusUnauthorized, "invalid_credentials", "Please sign in again")
		return
	}
	if err != nil {
		httpapi.Fail(c, http.StatusServiceUnavailable, "identity_unavailable", "Failed to establish session")
		return
	}

	h.setSessionCookie(c, rawToken, int(sessionsapp.DefaultSessionTTL.Seconds()))
	c.JSON(http.StatusOK, toCurrentUserResponse(acc))
}

// Logout godoc
// @Summary User logout
// @Description Revokes current session and clears session cookie.
// @Tags sessions
// @Produce json
// @Success 204 "No Content"
// @Failure 500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/identity/sessions/current [delete]
// @ID identityLogout
func (h *Handler) Logout(c *gin.Context) {
	if token := auth.Token(c.Request); token != "" {
		if err := h.sessions.RevokeSession(c.Request.Context(), token); err != nil {
			httpapi.Fail(c, http.StatusServiceUnavailable, "identity_unavailable", "Failed to revoke session")
			return
		}
	}
	h.setSessionCookie(c, "", -1)
	c.Status(http.StatusNoContent)
}

// GetCurrentUser godoc
// @Summary Get current user
// @Description Returns the profile of the currently authenticated user based on session cookie.
// @Security SessionCookie
// @Tags sessions
// @Produce json
// @Success 200 {object} CurrentUserResponse
// @Failure 401,403,500,503 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @Router /api/identity/me [get]
// @ID identityGetCurrentUser
func (h *Handler) GetCurrentUser(c *gin.Context) {
	c.JSON(http.StatusOK, toCurrentUserResponse(auth.Account(c)))
}
