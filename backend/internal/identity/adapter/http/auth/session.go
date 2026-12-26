// Package auth applies the identity module's HTTP session and role checks.
package auth

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	accountsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/accounts"
	sessionsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/sessions"
	accountsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/accounts"
	sessionsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/sessions"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

type accountKey struct{}

// Token only accepts the opaque session cookie, never a caller-provided user ID.
func Token(r *http.Request) string {
	cookie, err := r.Cookie(sessionsapp.SessionCookieName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cookie.Value)
}

// RequireSession resolves the active account once per protected identity request.
func RequireSession(tokens sessionsapp.Store, users accountsapp.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := Token(c.Request)
		if token == "" {
			httpapi.Fail(c, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}
		account, err := sessionsapp.Resolve(c.Request.Context(), tokens, users, token)
		switch {
		case errors.Is(err, sessionsdomain.ErrInvalidSession):
			httpapi.Fail(c, http.StatusUnauthorized, "session_invalid", "Invalid or expired session")
		case errors.Is(err, sessionsdomain.ErrInactiveAccount):
			httpapi.Fail(c, http.StatusForbidden, "account_suspended", "Account has been suspended")
		case err != nil:
			httpapi.Fail(c, http.StatusServiceUnavailable, "identity_unavailable", "Authentication temporarily unavailable")
		default:
			c.Set(accountKey{}, account)
			c.Next()
		}
	}
}

// Account is available only on routes protected by RequireSession.
func Account(c *gin.Context) *accountsdomain.Account {
	return c.MustGet(accountKey{}).(*accountsdomain.Account)
}

// RequireAdmin checks the current account's roles after session resolution.
func RequireAdmin(c *gin.Context) {
	if !slices.Contains(Account(c).Roles, "admin") {
		httpapi.Fail(c, http.StatusForbidden, "forbidden", "Admin privileges required")
		return
	}
	c.Next()
}
