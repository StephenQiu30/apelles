package app_test

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/app"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/infra/postgres"
)

func TestIPMembershipAccess(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for the PostgreSQL integration test")
	}
	db, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pool := db.Pool
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	accounts := identity.New(pool, db.GORM, identity.Config{})
	router := app.New(pool, accounts, app.Options{})
	call := func(method, path, body string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		if resp.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, resp.Code, status, resp.Body)
		}
		return resp
	}
	workspace := rand.Text()
	other := rand.Text()
	exec("INSERT INTO workspaces(id) VALUES ($1), ($2)", workspace, other)
	defer exec("DELETE FROM workspaces WHERE id IN ($1,$2)", workspace, other)
	user := func(label string) (string, *http.Cookie) {
		t.Helper()
		email := label + "-" + workspace + "@example.test"
		const password = "Studio-integration-123"
		id, err := accounts.BootstrapAdmin(t.Context(), email, password)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]string{"email": email, "password": password})
		return id, call("POST", "/api/identity/sessions", string(body), nil, 200).Result().Cookies()[0]
	}
	ownerID, owner := user("owner")
	memberID, member := user("member")
	foreignID, foreign := user("other")
	defer exec("DELETE FROM accounts WHERE id IN ($1,$2,$3)", ownerID, memberID, foreignID)
	defer exec("DELETE FROM studio_ips WHERE workspace_id IN ($1,$2)", workspace, other)
	exec("INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ($1,$3,'owner'),($1,$4,'member'),($2,$5,'owner')", workspace, other, ownerID, memberID, foreignID)
	path := "/api/studio/workspaces/" + workspace + "/ips"
	otherPath := "/api/studio/workspaces/" + other + "/ips"
	const title = "First studio IP"
	create := func(base string, actor *http.Cookie) string {
		t.Helper()
		res := call("POST", base, `{"title":"First studio IP"}`, actor, 201)
		var ip struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &ip); err != nil || ip.ID == "" {
			t.Fatalf("invalid project: %s", res.Body)
		}
		return base + "/" + ip.ID
	}
	call("POST", path, `{"title":"private"}`, nil, 401)
	call("POST", path, `{"title":"private"}`, member, 403)
	call("POST", path, `{"title":"private"}`, foreign, 403)
	call("POST", path, `{"title":"  "}`, owner, 400)
	detail := create(path, owner)
	second := create(otherPath, foreign)
	call("GET", second, "", owner, 403)
	call("GET", otherPath+strings.TrimPrefix(detail, path), "", foreign, 403)
	if resp := call("GET", path, "", member, 200); strings.Contains(resp.Body.String(), title) {
		t.Fatal("unassigned IP leaked through list")
	}
	call("GET", detail, "", member, 403)
	memberPath := detail + "/members/" + memberID
	call("DELETE", detail+"/members/"+ownerID, "", owner, 403)
	call("PUT", detail+"/members/"+foreignID, "", owner, 403)
	call("PUT", memberPath, "", owner, 204)
	call("PUT", memberPath, "", owner, 204)
	if resp := call("GET", path, "", member, 200); !strings.Contains(resp.Body.String(), title) {
		t.Fatal("assigned IP absent")
	}
	var memberView struct {
		Members json.RawMessage `json:"members"`
	}
	if err := json.Unmarshal(call("GET", detail, "", member, 200).Body.Bytes(), &memberView); err != nil || memberView.Members != nil {
		t.Fatalf("unexpected roster for ordinary member: %s (%v)", memberView.Members, err)
	}
	var ownerView struct {
		Members []struct {
			UserID   string `json:"userId"`
			Assigned bool   `json:"assigned"`
			Name     string `json:"name"`
		} `json:"members"`
	}
	if err := json.Unmarshal(call("GET", detail, "", owner, 200).Body.Bytes(), &ownerView); err != nil {
		t.Fatal(err)
	}
	if len(ownerView.Members) != 1 || ownerView.Members[0].UserID != memberID || !ownerView.Members[0].Assigned || ownerView.Members[0].Name == "" {
		t.Fatalf("unexpected owner roster: %+v", ownerView.Members)
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM workspace_members WHERE workspace_id=$1 AND user_id=$2", workspace, ownerID); err == nil {
		t.Fatal("deleting the project owner silently removed their projects")
	}
	call("DELETE", memberPath, "", member, 403)
	call("DELETE", memberPath, "", owner, 204)
	call("DELETE", memberPath, "", owner, 204)
	call("GET", detail, "", member, 403)
	call("PUT", memberPath, "", owner, 204)
	exec("UPDATE workspace_members SET revoked_at = now() WHERE workspace_id=$1 AND user_id=$2", workspace, memberID)
	call("GET", detail, "", member, 403)
	call("PUT", memberPath, "", owner, 403)
}
