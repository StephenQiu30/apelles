package app_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	_ "github.com/StephenQiu30/apelles/backend/api"
	"github.com/StephenQiu30/apelles/backend/internal/app"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
)

func TestSwaggerMatchesRouter(t *testing.T) {
	router := app.New(nil, identity.New(nil, nil, identity.Config{}), app.Options{SwaggerEnabled: true})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("GET", "/swagger/doc.json", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("Swagger endpoint returned %d", response.Code)
	}
	var contract struct {
		BasePath            string
		SecurityDefinitions map[string]struct{ Type, In, Name string }
		Paths               map[string]map[string]struct {
			OperationID string
			Security    []map[string][]string
			Responses   map[string]struct {
				Headers map[string]json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &contract); err != nil {
		t.Fatal(err)
	}
	if contract.BasePath != "/" {
		t.Fatalf("unexpected API base path %q", contract.BasePath)
	}
	scheme := contract.SecurityDefinitions["SessionCookie"]
	if scheme.Type != "apiKey" || scheme.In != "header" || scheme.Name != "Cookie" {
		t.Fatal("missing session cookie security definition")
	}
	params := regexp.MustCompile(`[:*]([^/]+)`)
	ids := map[string]bool{}
	for _, route := range router.Routes() {
		if !strings.HasPrefix(route.Path, "/api/") {
			continue
		}
		path := params.ReplaceAllString(route.Path, "{$1}")
		method := strings.ToLower(route.Method)
		op, ok := contract.Paths[path][method]
		if !ok {
			t.Errorf("missing Swagger operation for %s %s", route.Method, path)
			continue
		}
		delete(contract.Paths[path], method)
		if op.OperationID == "" || ids[op.OperationID] {
			t.Errorf("missing or duplicate operation ID for %s %s", route.Method, path)
		}
		ids[op.OperationID] = true
		for status, response := range op.Responses {
			if response.Headers["X-Request-ID"] == nil {
				t.Errorf("missing X-Request-ID on %s response %s", op.OperationID, status)
			}
		}
		switch op.OperationID {
		case "identityGetCurrentUser", "identityUpdateMe", "identityListAccounts":
			if len(op.Security) == 0 {
				t.Errorf("%s must require a session", op.OperationID)
			}
		case "getHealth", "identityLogin", "identityRegister", "communityListPosts", "communityGetReaction":
			if len(op.Security) != 0 {
				t.Errorf("%s must allow guests", op.OperationID)
			}
		}
		if len(op.Security) == 0 {
			continue
		}
		if _, ok := op.Security[0]["SessionCookie"]; !ok || len(op.Security) != 1 {
			t.Errorf("unexpected security scheme on %s", op.OperationID)
			continue
		}
		for _, status := range []string{"401", "403", "503"} {
			if _, ok := op.Responses[status]; !ok {
				t.Errorf("missing authentication response %s for %s", status, op.OperationID)
			}
		}
		// Authenticated routes must reject guests before executing the use case.
		t.Run(op.OperationID, func(t *testing.T) {
			request := httptest.NewRequest(route.Method, params.ReplaceAllString(route.Path, "test"), nil)
			request.Header.Set("X-User-ID", "admin")
			result := httptest.NewRecorder()
			router.ServeHTTP(result, request)
			assertFailure(t, result, http.StatusUnauthorized, "")
		})
	}
	for path, operations := range contract.Paths {
		for method := range operations {
			t.Errorf("Swagger operation has no route: %s %s", method, path)
		}
	}
}
