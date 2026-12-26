package assistant

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

var (
	ErrIdentityUnavailable = errors.New("authentication temporarily unavailable")
	ErrUnauthorized        = errors.New("valid authenticated session required")
	ErrAccountSuspended    = errors.New("account is suspended")
	ErrForbidden           = errors.New("insufficient permissions")
)

// Actor represents a verified caller resolved from an opaque session via the identity service.
type Actor struct {
	UserID        string   `json:"userId"`
	Email         string   `json:"email"`
	EmailVerified bool     `json:"emailVerified"`
	Roles         []string `json:"roles"`
	AccountStatus string   `json:"accountStatus"`
}

// HasRole checks whether the actor holds the given role.
func (a *Actor) HasRole(role string) bool {
	if a == nil {
		return false
	}
	for _, r := range a.Roles {
		if strings.EqualFold(strings.TrimSpace(r), role) {
			return true
		}
	}
	return false
}

// IsAdmin returns true when the actor holds the admin role.
func (a *Actor) IsAdmin() bool {
	return a.HasRole("admin")
}

// SessionResolver resolves an opaque ai2_session cookie into a verified Actor.
type SessionResolver func(ctx context.Context, opaqueSession string) (*Actor, error)

func (m *Handler) authenticate(c *gin.Context) (*Actor, bool) {
	cookie := identity.SessionToken(c.Request)
	if cookie == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", ErrUnauthorized.Error())
		return nil, false
	}
	actor, err := m.sessionResolver(c.Request.Context(), cookie)
	if err != nil {
		if errors.Is(err, ErrIdentityUnavailable) {
			fail(c, http.StatusServiceUnavailable, "identity_unavailable", ErrIdentityUnavailable.Error())
			return nil, false
		}
		if errors.Is(err, ErrAccountSuspended) {
			fail(c, http.StatusForbidden, "account_suspended", ErrAccountSuspended.Error())
			return nil, false
		}
		fail(c, http.StatusUnauthorized, "unauthorized", ErrUnauthorized.Error())
		return nil, false
	}
	if actor == nil || strings.TrimSpace(actor.UserID) == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", ErrUnauthorized.Error())
		return nil, false
	}
	if strings.EqualFold(actor.AccountStatus, "suspended") {
		fail(c, http.StatusForbidden, "account_suspended", ErrAccountSuspended.Error())
		return nil, false
	}
	return actor, true
}

func (m *Handler) requireAdmin(c *gin.Context) (*Actor, bool) {
	actor, ok := m.authenticate(c)
	if !ok {
		return nil, false
	}
	if !actor.IsAdmin() {
		fail(c, http.StatusForbidden, "forbidden", "admin role required")
		return nil, false
	}
	return actor, true
}
