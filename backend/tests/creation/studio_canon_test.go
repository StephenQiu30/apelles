package creation_test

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

type canonTestVersion struct {
	ID, Content, CreatedBy, ApprovedBy, ApprovedAt string
	Number                                         int
}

type canonTestItem struct {
	ID, Kind, Title, CurrentVersionID string
	Versions                          []canonTestVersion
}

type canonTestReference struct {
	CanonID string
	Version canonTestVersion
}

func TestCanonApproval(t *testing.T) {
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
	call := func(method, path, body string, session *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if session != nil {
			req.AddCookie(session)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	expect := func(code int, res *httptest.ResponseRecorder, out any) {
		t.Helper()
		if res.Code != code {
			t.Fatalf("got %d, want %d: %s", res.Code, code, res.Body)
		}
		if out != nil {
			if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}

	workspace, ip, otherIP := rand.Text(), rand.Text(), rand.Text()
	exec("INSERT INTO workspaces(id) VALUES($1)", workspace)
	defer exec("DELETE FROM workspaces WHERE id=$1", workspace)
	account := func(label string) (string, string) {
		t.Helper()
		email := label + "-" + workspace + "@example.test"
		id, err := accounts.BootstrapAdmin(t.Context(), email, "Studio-integration-123")
		if err != nil {
			t.Fatal(err)
		}
		return id, email
	}
	login := func(email string) *http.Cookie {
		t.Helper()
		res := call("POST", "/api/identity/sessions", `{"email":"`+email+`","password":"Studio-integration-123"}`, nil)
		expect(200, res, nil)
		return res.Result().Cookies()[0]
	}
	ownerID, ownerEmail := account("owner")
	memberID, memberEmail := account("member")
	defer exec("DELETE FROM accounts WHERE id IN ($1,$2)", ownerID, memberID)
	exec("INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ($1,$2,'owner'), ($1,$3,'member')", workspace, ownerID, memberID)
	exec("INSERT INTO studio_ips(workspace_id,id,title,owner_id) VALUES ($1,$2,'IP',$4), ($1,$3,'Other IP',$4)", workspace, ip, otherIP, ownerID)
	defer exec("DELETE FROM studio_ips WHERE workspace_id=$1", workspace)
	exec("INSERT INTO studio_ip_members(workspace_id,ip_id,user_id) VALUES ($1,$2,$3)", workspace, ip, memberID)
	owner, member := login(ownerEmail), login(memberEmail)
	project := "/api/studio/workspaces/" + workspace + "/ips/" + ip
	base := project + "/canons"
	memberPath := project + "/members/" + memberID
	reviewerPath := memberPath + "/canon-reviewer"
	checkReviewer := func(want bool) {
		t.Helper()
		var viewed struct {
			Project struct {
				Role            string
				CanApproveCanon bool
			}
			Members []struct {
				UserID                    string
				Assigned, CanApproveCanon bool
			}
		}
		expect(200, call("GET", project, "", member), &viewed)
		if viewed.Project.Role != "member" || viewed.Project.CanApproveCanon != want || len(viewed.Members) != 0 {
			t.Fatalf("incorrect member view: %+v", viewed)
		}
		expect(200, call("GET", project, "", owner), &viewed)
		if !viewed.Project.CanApproveCanon || len(viewed.Members) != 1 || viewed.Members[0].UserID != memberID || !viewed.Members[0].Assigned || viewed.Members[0].CanApproveCanon != want {
			t.Fatalf("incorrect owner roster: %+v", viewed)
		}
	}
	create := func(kind string) canonTestItem {
		t.Helper()
		var item canonTestItem
		expect(201, call("POST", base, `{"kind":"`+kind+`","title":"设定","content":"初稿"}`, member), &item)
		if item.ID == "" || item.Kind != kind || item.CurrentVersionID != "" || len(item.Versions) != 1 || item.Versions[0].Number != 1 || item.Versions[0].CreatedBy != memberID {
			t.Fatalf("invalid first draft: %+v", item)
		}
		return item
	}
	character := create("character")
	create("world")
	create("timeline")
	expect(400, call("POST", base, `{"kind":"other","title":"其他","content":"草稿"}`, owner), nil)
	var confirmed struct{ Items []canonTestReference }
	expect(200, call("GET", base+"/confirmed", "", member), &confirmed)
	if confirmed.Items == nil || len(confirmed.Items) != 0 {
		t.Fatalf("unexpected initial production choices: %+v", confirmed.Items)
	}
	versions := base + "/" + character.ID + "/versions"
	first := character.Versions[0]
	firstPath := versions + "/" + first.ID
	expect(404, call("GET", firstPath, "", member), nil)
	expect(403, call("POST", firstPath+"/approval", `{"expectedCurrentId":""}`, member), nil)
	expect(400, call("POST", firstPath+"/approval", `{}`, owner), nil)
	expect(400, call("POST", firstPath+"/approval", `{"expectedCurrentId":null}`, owner), nil)
	var v1 canonTestVersion
	expect(200, call("POST", firstPath+"/approval", `{"expectedCurrentId":""}`, owner), &v1)
	if v1.ID != first.ID || v1.ApprovedBy != ownerID || v1.ApprovedAt == "" {
		t.Fatalf("invalid approval record: %+v", v1)
	}
	draft := func(content string) canonTestVersion {
		t.Helper()
		var v canonTestVersion
		expect(201, call("POST", versions, `{"content":"`+content+`"}`, member), &v)
		return v
	}
	second, third := draft("第二稿"), draft("第三稿")
	if second.Number != 2 || third.Number != 3 {
		t.Fatalf("invalid candidate numbers: %+v, %+v", second, third)
	}
	expect(200, call("GET", base+"/confirmed", "", member), &confirmed)
	if len(confirmed.Items) != 1 || confirmed.Items[0].Version.ID != v1.ID {
		t.Fatalf("drafts changed current version: %+v", confirmed.Items)
	}
	checkReviewer(false)
	expect(403, call("PUT", reviewerPath, "", member), nil)
	expect(403, call("PUT", strings.Replace(reviewerPath, "/"+ip+"/", "/"+otherIP+"/", 1), "", owner), nil)
	expect(204, call("PUT", reviewerPath, "", owner), nil)
	checkReviewer(true)
	expect(403, call("DELETE", memberPath, "", member), nil)
	race := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	approve := func(candidate string, session *http.Cookie) {
		<-race
		responses <- call("POST", versions+"/"+candidate+"/approval", `{"expectedCurrentId":"`+v1.ID+`"}`, session)
	}
	go approve(second.ID, owner)
	go approve(third.ID, member)
	close(race)
	accepted, rejected := <-responses, <-responses
	if accepted.Code != 200 {
		accepted, rejected = rejected, accepted
	}
	var winner canonTestVersion
	expect(200, accepted, &winner)
	var conflict struct{ Error string }
	expect(409, rejected, &conflict)
	wantApprover := map[string]string{second.ID: ownerID, third.ID: memberID}[winner.ID]
	if conflict.Error != "canon_version_conflict" || wantApprover == "" || winner.ApprovedBy != wantApprover || winner.ApprovedAt == "" {
		t.Fatalf("invalid concurrent result: %+v, %+v", winner, conflict)
	}
	loser := third
	if winner.ID == third.ID {
		loser = second
	}

	var list struct{ Items []canonTestItem }
	expect(200, call("GET", base, "", member), &list)
	if len(list.Items) != 3 {
		t.Fatalf("unexpected settings after reload: %+v", list)
	}
	var reloaded canonTestItem
	for _, item := range list.Items {
		if item.ID == character.ID {
			reloaded = item
		}
	}
	if reloaded.CurrentVersionID != winner.ID || len(reloaded.Versions) != 3 {
		t.Fatalf("invalid pointer or history: %+v", reloaded)
	}
	if reloaded.Versions[0].ID != third.ID || reloaded.Versions[1].ID != second.ID || reloaded.Versions[2] != v1 {
		t.Fatalf("incorrect version history order or contents: %+v", reloaded)
	}
	for _, v := range reloaded.Versions {
		if v.ID == loser.ID && (v.ApprovedAt != "" || v.ApprovedBy != "") {
			t.Fatalf("conflicted candidate acquired approval: %+v", v)
		}
	}
	expect(200, call("GET", base+"/confirmed", "", member), &confirmed)
	if len(confirmed.Items) != 1 || confirmed.Items[0].CanonID != character.ID || confirmed.Items[0].Version.ID != winner.ID {
		t.Fatalf("invalid production selection: %+v", confirmed.Items)
	}
	var historical canonTestReference
	expect(200, call("GET", firstPath, "", member), &historical)
	if historical.Version != v1 || historical.Version.Content != "初稿" || historical.CanonID != character.ID {
		t.Fatalf("invalid historical reference: %+v", historical)
	}
	expect(404, call("GET", versions+"/"+loser.ID, "", member), nil)
	expect(404, call("GET", strings.Replace(firstPath, "/"+ip+"/", "/"+otherIP+"/", 1), "", owner), nil)
	expect(409, call("POST", firstPath+"/approval", `{"expectedCurrentId":"`+winner.ID+`"}`, owner), nil)
	expect(401, call("GET", firstPath, "", nil), nil)

	var retried canonTestVersion
	expect(200, call("POST", versions+"/"+loser.ID+"/approval", `{"expectedCurrentId":"`+winner.ID+`"}`, member), &retried)
	if retried.ID != loser.ID || retried.ApprovedBy != memberID || retried.ApprovedAt == "" {
		t.Fatalf("reviewer's approval after reload missing: %+v", retried)
	}
	next := draft("待确认的修订")
	approveNext := func(session *http.Cookie, status int) {
		t.Helper()
		expect(status, call("POST", versions+"/"+next.ID+"/approval", `{"expectedCurrentId":"`+retried.ID+`"}`, session), nil)
	}
	expect(204, call("DELETE", reviewerPath, "", owner), nil)
	checkReviewer(false)
	approveNext(member, 403)
	draft("撤回审阅后仍可制作")
	expect(204, call("PUT", reviewerPath, "", owner), nil)

	checkRevoked := func() {
		t.Helper()
		expect(403, call("GET", base, "", member), nil)
		expect(403, call("GET", base+"/confirmed", "", member), nil)
		expect(403, call("GET", firstPath, "", member), nil)
		expect(403, call("POST", versions, `{"content":"撤权草稿"}`, member), nil)
	}
	expect(204, call("DELETE", memberPath, "", owner), nil)
	checkRevoked()
	approveNext(member, 403)
	expect(403, call("PUT", reviewerPath, "", owner), nil)
	expect(204, call("PUT", memberPath, "", owner), nil)
	checkReviewer(false)
	approveNext(member, 403)
	expect(204, call("PUT", reviewerPath, "", owner), nil)
	exec("UPDATE workspace_members SET revoked_at=now() WHERE workspace_id=$1 AND user_id=$2", workspace, memberID)
	checkRevoked()
	approveNext(member, 403)
	expect(403, call("PUT", reviewerPath, "", owner), nil)
	exec("UPDATE workspace_members SET revoked_at=now() WHERE workspace_id=$1 AND user_id=$2", workspace, ownerID)
	approveNext(owner, 403)
}
