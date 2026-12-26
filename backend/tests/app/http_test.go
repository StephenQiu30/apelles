package app_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/agent"
	"github.com/StephenQiu30/apelles/backend/internal/app"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

func testRouter() *gin.Engine {
	return app.New(nil, identity.New(nil, nil, identity.Config{}), app.Options{Agent: agent.Config{Disabled: true}})
}

func assertFailure(t *testing.T, res *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var body struct {
		Error     string `json:"error"`
		RequestID string `json:"requestId"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if res.Code != status || body.Error == "" || (code != "" && body.Error != code) || body.RequestID == "" || body.RequestID != res.Header().Get("X-Request-ID") {
		t.Fatalf("got %d %s, want %d %s with matching request ID", res.Code, res.Body, status, code)
	}
}

func TestCommonHTTPResponses(t *testing.T) {
	r := testRouter()
	ids := make(map[string]bool)
	for _, tc := range []struct {
		method, path, body string
		status             int
		code               string
	}{
		{"GET", "/missing", "", 404, "not_found"},
		{"GET", "/swagger/index.html", "", 404, "not_found"},
		{"POST", "/api/health", "", 405, "method_not_allowed"},
		{"GET", "/api/identity/me", "", 401, "unauthorized"},
		{"GET", "/api/identity/accounts", "", 401, "unauthorized"},
		{"POST", "/api/identity/sessions", "null", 400, "invalid_request"},
		{"POST", "/api/identity/sessions", "{}", 400, "invalid_request"},
		{"POST", "/api/identity/sessions", `{"email":"test@example.org","password":"private"} {}`, 400, "invalid_request"},
		{"POST", "/api/identity/sessions", `{"email":"test@example.org","password":"private"}!`, 400, "invalid_request"},
		{"POST", "/api/identity/sessions", strings.Repeat("x", (1<<20)+1), 413, "request_too_large"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("X-Request-ID", "untrusted")
		req.Header.Set("X-User-ID", "admin")
		req.Header.Set("Authorization", "Bearer private")
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		assertFailure(t, res, tc.status, tc.code)
		id := res.Header().Get("X-Request-ID")
		if ids[id] || id == "untrusted" || strings.Contains(res.Body.String(), "private") {
			t.Fatalf("unsafe response for %s", tc.path)
		}
		ids[id] = true
	}
}

func TestRecoveryKeepsSecretsOutOfResponseAndLogs(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	r := testRouter()
	r.POST("/panic/:id", func(c *gin.Context) {
		if httpapi.RequestID(c.Request.Context()) == "" {
			t.Error("request ID missing from context")
		}
		panic("private-panic")
	})
	req := httptest.NewRequest("POST", "/panic/private-id?token=private-query", strings.NewReader("private-body"))
	req.Header.Set("Cookie", "ai2_session=private-cookie")
	req.Header.Set("Authorization", "Bearer private-token")
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	assertFailure(t, res, 500, "internal_error")
	if strings.Contains(res.Body.String()+logs.String(), "private") || !strings.Contains(logs.String(), res.Header().Get("X-Request-ID")) {
		t.Fatal("expected a redacted log linked to the request ID")
	}
	r.GET("/stream", func(c *gin.Context) {
		c.String(http.StatusOK, "already written")
		panic("private-panic")
	})
	res = httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest("GET", "/stream", nil))
	if res.Body.String() != "already written" || res.Code != 200 {
		t.Fatalf("recovery appended an error to an already-started response: %s", res.Body)
	}
}

func TestBrowserOriginAndForwardedAddress(t *testing.T) {
	r := testRouter()
	r.POST("/origin", func(c *gin.Context) {
		c.String(http.StatusOK, c.ClientIP())
	})
	for _, tc := range []struct {
		origin, site string
		status       int
	}{
		{"https://foreign.invalid", "", 403},
		{"", "cross-site", 403},
		{"https://example.org", "same-origin", 200},
		{"", "", 200},
	} {
		req := httptest.NewRequest("POST", "https://example.org/origin", nil)
		req.RemoteAddr = "192.0.2.1:3312"
		req.Header.Set("X-Forwarded-For", "192.0.2.2")
		req.Header.Set("X-Real-IP", "192.0.2.3")
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		if tc.status == 403 {
			assertFailure(t, res, 403, "origin_forbidden")
		} else if res.Code != http.StatusOK || res.Body.String() != "192.0.2.1" {
			t.Errorf("unexpected status or client address: %d %s", res.Code, res.Body)
		}
	}
}
