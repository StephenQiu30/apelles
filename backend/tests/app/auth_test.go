package app_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/app"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	accountsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/accounts"
	sessionsapp "github.com/StephenQiu30/apelles/backend/internal/identity/application/sessions"
	accountsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/accounts"
	sessionsdomain "github.com/StephenQiu30/apelles/backend/internal/identity/domain/sessions"
)

var errStorage = errors.New("private postgres failure")

type unavailableSessions struct{ sessionsapp.Store }

func (unavailableSessions) GetSession(context.Context, string) (*sessionsdomain.Session, error) {
	return nil, errStorage
}

func (unavailableSessions) RevokeSession(context.Context, string) error { return errStorage }

type unavailableAccounts struct{ accountsapp.Store }

func (unavailableAccounts) CreateAccount(context.Context, string, string, string) (*accountsdomain.Account, string, error) {
	return nil, "", errStorage
}

func (unavailableAccounts) GetAccountByEmail(context.Context, string) (*accountsdomain.Account, error) {
	return nil, errStorage
}

func TestUnavailableIdentityIsNotInvalidCredentials(t *testing.T) {
	accounts := identity.NewWithStores(unavailableAccounts{}, unavailableSessions{}, nil, identity.Options{})
	r := app.New(nil, accounts, app.Options{})
	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/identity/accounts"},
		{"POST", "/api/identity/sessions"},
		{"DELETE", "/api/identity/sessions/current"},
		{"GET", "/api/identity/me"},
		{"PATCH", "/api/identity/me"},
		{"GET", "/api/identity/accounts"},
		{"GET", "/api/commerce/orders"},
		{"GET", "/api/learning/me/courses"},
		{"GET", "/api/community/notifications"},
		{"GET", "/api/assistant/models"},
		{"GET", "/api/studio/workspaces/test/access"},
		{"GET", "/api/studio/workspaces/test/ips/ip/knowledge/sources"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"email":"user@example.org","password":"private-user"}`))
			req.AddCookie(&http.Cookie{Name: identity.SessionCookieName, Value: "token"})
			res := httptest.NewRecorder()
			r.ServeHTTP(res, req)
			if res.Code != 503 || strings.Contains(res.Body.String(), "private") || len(res.Result().Cookies()) != 0 {
				t.Fatalf("got %d %s, expected redacted 503 without setting or clearing cookies", res.Code, res.Body)
			}
			code := ""
			if strings.HasPrefix(tc.path, "/api/identity/") {
				code = "identity_unavailable"
			}
			assertFailure(t, res, 503, code)
		})
	}
}
