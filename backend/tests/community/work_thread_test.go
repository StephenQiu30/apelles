package community_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/app"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/infra/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestWorkThread exercises real session resolution, published-work authorization
// and the existing PostgreSQL post, comment and moderation paths together.
func TestWorkThread(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := t.Context()
	base, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	schema := pgx.Identifier{"work_thread_" + strings.ToLower(rand.Text())}.Sanitize()
	if _, err = base.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := base.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := postgres.FromPool(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	ddl, err := os.ReadFile("../../schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(ddl))
	ids := identity.New(pool, db.GORM, identity.Config{})
	router := app.New(pool, ids, app.Options{})
	call := func(method, path, cookie string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s expected %d got %d: %s", method, path, want, res.Code, res.Body)
		}
		return res
	}
	user := func(email string) (string, string) {
		t.Helper()
		id, err := ids.BootstrapAdmin(ctx, email, "WorkDiscussion-123")
		if err != nil {
			t.Fatal(err)
		}
		res := call("POST", "/api/identity/sessions", "", map[string]string{"email": email, "password": "WorkDiscussion-123"}, 200)
		return id, res.Result().Cookies()[0].String()
	}
	owner, admin := user("owner@example.test")
	readerID, reader := user("reader@example.test")
	exec("UPDATE accounts SET roles=ARRAY['student'] WHERE id=$1", readerID)
	exec("INSERT INTO workspaces(id) VALUES('studio')")
	exec("INSERT INTO workspace_members(workspace_id,user_id,role) VALUES('studio',$1,'owner')", owner)
	exec("INSERT INTO studio_ips(workspace_id,id,title,owner_id) VALUES('studio','ip','试点',$1)", owner)
	exec("INSERT INTO studio_works(id,workspace_id,ip_id,title) VALUES('film','studio','ip','海边')")
	exec("INSERT INTO studio_script_versions(work_id,id,number,scenes,created_by) VALUES('film','script',1,'[]',$1)", owner)
	exec("INSERT INTO studio_storyboard_versions(work_id,id,number,script_version_id,shots,created_by) VALUES('film','board',1,'script','[]',$1)", owner)
	exec("INSERT INTO studio_renders(id,work_id,board_id,reviewer_id,asset_ids,status,object_key,object_version,size_bytes) VALUES('render','film','board',$1,'{}','ready','fixture','1',1)", owner)
	const posts = "/api/community/posts"
	list := posts + "?scope=work&workId=film"
	create := map[string]string{"scope": "work", "workId": "film", "title": "海边的浪", "publicSummary": "公开讨论摘要", "body": "需登录的制作讨论"}
	call("POST", posts, reader, create, 404)
	call("GET", list, "", nil, 404)
	exec("INSERT INTO studio_releases(work_id,render_id,title,intro,breakdown,publisher_id,withdrawal_cursor) VALUES('film','render','海边','剧情','过程',$1,0)", owner)
	call("POST", posts, "", create, 401)
	exec("UPDATE accounts SET email_verified=false WHERE id=$1", readerID)
	call("POST", posts, reader, create, 403)
	exec("UPDATE accounts SET email_verified=true WHERE id=$1", readerID)
	idFrom := func(res *httptest.ResponseRecorder) string {
		t.Helper()
		var record struct{ ID string }
		if err := json.Unmarshal(res.Body.Bytes(), &record); err != nil || record.ID == "" {
			t.Fatalf("missing id: %s", res.Body)
		}
		return record.ID
	}
	create["requestId"] = "work-post-submit"
	thread := idFrom(call("POST", posts, reader, create, 201))
	p := posts + "/" + thread
	if listing := call("GET", list, "", nil, 200).Body.String(); !strings.Contains(listing, thread) || strings.Contains(listing, create["body"]) {
		t.Fatal(listing)
	}
	if global := call("GET", posts, "", nil, 200).Body.String(); strings.Contains(global, thread) {
		t.Fatal("work post leaked into global list")
	}
	comment := idFrom(call("POST", p+"/comments", admin, map[string]string{"body": "第一条评论"}, 201))
	call("POST", p+"/comments", reader, map[string]string{"parentCommentId": comment, "body": "回复作者"}, 201)
	detail := call("GET", p, reader, nil, 200).Body.String()
	if !strings.Contains(detail, `"workId":"film"`) || !strings.Contains(detail, "回复作者") {
		t.Fatal(detail)
	}
	report := idFrom(call("POST", "/api/community/reports", admin, map[string]string{"targetType": "post", "targetId": thread, "reason": "违规内容"}, 201))
	decision := map[string]string{"decision": "approved", "reason": "运营核实后隐藏"}
	call("POST", "/api/community/reports/"+report+"/review", reader, decision, 403)
	call("POST", "/api/community/reports/"+report+"/review", admin, decision, 200)
	for _, cookie := range []string{"", reader, admin} {
		if s := call("GET", p, cookie, nil, 410).Body.String(); strings.Contains(s, create["body"]) || strings.Contains(s, "回复作者") {
			t.Fatal(s)
		}
	}
	if s := call("GET", list, "", nil, 200).Body.String(); strings.Contains(s, thread) {
		t.Fatal(s)
	}
	call("POST", posts, reader, create, 410)
	delete(create, "requestId")
	other := idFrom(call("POST", posts, reader, create, 201))
	exec("UPDATE studio_releases SET active=false WHERE work_id='film'")
	call("GET", posts+"/"+other, reader, nil, 404)
	call("POST", posts+"/"+other+"/comments", reader, map[string]string{"body": "晚到回复"}, 404)
	call("GET", list, "", nil, 404)
	delete(create, "workId")
	create["scope"] = "global"
	legacy := idFrom(call("POST", posts, reader, create, 201))
	call("GET", posts+"/"+legacy, reader, nil, 200)
}
