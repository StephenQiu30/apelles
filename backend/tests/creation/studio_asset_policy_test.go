package creation_test

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/app"
	"github.com/StephenQiu30/apelles/backend/internal/creation"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/identity/application/sessions"
	"github.com/StephenQiu30/apelles/backend/internal/infra/postgres"
)

func TestAssetWithdrawal(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for the PostgreSQL integration test")
	}
	ctx := t.Context()
	db, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pool := db.Pool
	accounts := identity.New(pool, db.GORM, identity.Config{})
	policy := creation.New(pool, accounts, nil)
	router := app.New(pool, accounts, app.Options{})
	call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	expect := func(code int, res *httptest.ResponseRecorder, dest any) {
		t.Helper()
		if res.Code != code {
			t.Fatalf("got %d, want %d: %s", res.Code, code, res.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(res.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	workspace, otherWorkspace, ip, version := rand.Text(), rand.Text(), rand.Text(), rand.Text()
	base := "/api/studio/workspaces/" + workspace + "/ips/" + ip + "/assets/" + version
	expect(401, call("GET", base+"/policy", "", nil), nil)
	exec("INSERT INTO workspaces(id) VALUES ($1),($2)", workspace, otherWorkspace)
	defer exec("DELETE FROM workspaces WHERE id IN ($1,$2)", workspace, otherWorkspace)
	newActor := func() (string, *http.Cookie) {
		t.Helper()
		id, token := rand.Text(), rand.Text()
		exec("INSERT INTO accounts (id,email,password_hash) VALUES ($1,$2,'unused')", id, id+"@example.test")
		exec("INSERT INTO sessions (id,user_id,expires_at) VALUES ($1,$2,now()+interval '1 hour')", sessions.HashToken(token), id)
		return id, &http.Cookie{Name: identity.SessionCookieName, Value: token}
	}
	ownerID, owner := newActor()
	memberID, member := newActor()
	otherID, other := newActor()
	defer exec("DELETE FROM accounts WHERE id IN ($1,$2,$3)", ownerID, memberID, otherID)
	exec("INSERT INTO workspace_members (workspace_id,user_id,role) VALUES ($1,$3,'owner'),($1,$4,'member'),($2,$5,'owner')", workspace, otherWorkspace, ownerID, memberID, otherID)
	exec("INSERT INTO studio_ips (workspace_id,id,title,owner_id) VALUES ($1,$2,'IP',$3)", workspace, ip, ownerID)
	defer exec("DELETE FROM studio_ips WHERE workspace_id=$1", workspace)
	exec("INSERT INTO studio_ip_members VALUES ($1,$2,$3)", workspace, ip, memberID)
	seedVersion := func(workspace, ip, version, uploaderID string) {
		exec(`INSERT INTO studio_asset_uploads (workspace_id,ip_id,id,user_id,object_key,title,content_type,size_bytes,sha256,expires_at)
		VALUES ($1,$2,$3,$4,$5,'内部图','image/png',4,'test',now())`, workspace, ip, version, uploaderID, "internal/"+workspace+"/"+version)
		exec(`INSERT INTO studio_asset_versions (workspace_id,ip_id,id,object_version,title,source,credit,scope,content_type,size_bytes)
		VALUES ($1,$2,$3,'locked-1','内部图','合同条款','作者署名','仅用于授权用途','image/png',4)`, workspace, ip, version)
		exec("INSERT INTO studio_asset_policies (workspace_id,ip_id,asset_version_id) VALUES ($1,$2,$3)", workspace, ip, version)
	}
	seedVersion(workspace, ip, version, memberID)
	authorize := func(purpose string, actor *http.Cookie) *httptest.ResponseRecorder {
		return call("GET", base+"/authorization?purpose="+purpose, "", actor)
	}
	body := func(purpose, decision string, revision int64) string {
		return fmt.Sprintf(`{"purpose":%q,"decision":%q,"expectedRevision":%d}`, purpose, decision, revision)
	}
	set := func(purpose, decision string, revision int64, actor *http.Cookie) *httptest.ResponseRecorder {
		return call("PUT", base+"/policy", body(purpose, decision, revision), actor)
	}
	checkOpen := func(purpose string, want bool, rev int64) {
		t.Helper()
		got, allowed, err := policy.CheckOpenAssetUse(ctx, workspace, ip, version, purpose)
		if err != nil || allowed != want || got != rev {
			t.Fatalf("%s downstream grant: revision %d, allowed %v: %v", purpose, got, allowed, err)
		}
	}
	var initial domain.AssetPolicy
	expect(200, call("GET", base+"/policy", "", owner), &initial)
	if initial.Revision != 0 || initial.AssetVersionID != version || !slices.Equal(initial.AllowedPurposes, []string{"browse", "production"}) {
		t.Fatalf("unexpected initial policy: %+v", initial)
	}
	expect(403, call("GET", base+"/policy/audit", "", member), nil)
	expect(403, call("GET", base+"/policy", "", member), nil)
	expect(403, set("remix", "open", 0, member), nil)
	reviewerPath := "/api/studio/workspaces/" + workspace + "/ips/" + ip + "/members/" + memberID + "/canon-reviewer"
	expect(204, call("PUT", reviewerPath, "", owner), nil)
	expect(403, set("remix", "open", 0, member), nil)
	expect(403, call("GET", base+"/policy/audit", "", member), nil)
	expect(403, authorize("production", other), nil)
	expect(403, authorize("publish", owner), nil)
	expect(200, authorize("production", member), nil)
	expect(403, authorize("remix", member), nil)
	checkOpen("remix", false, 0)
	if _, err := policy.PublicAssetAttribution(ctx, workspace, ip, version); !errors.Is(err, creation.ErrAttributionNotFound) {
		t.Fatalf("internal attribution visible: %v", err)
	}
	expect(400, call("PUT", base+"/policy", `{"purpose":"remix","decision":"open"}`, owner), nil)
	expect(400, set("remix", "approve", 0, owner), nil)
	expect(400, set("everything", "open", 0, owner), nil)
	expect(400, set("remix", "open", -1, owner), nil)
	expect(200, set("download", "approve", 0, owner), nil)
	expect(200, set("remix", "open", 1, owner), nil)
	checkOpen("remix", true, 2)
	expect(200, authorize("remix", member), nil)
	var change domain.AssetPolicy
	expect(200, set("remix", "withdraw", 2, owner), &change)
	if change.Revision != 3 || slices.Contains(change.AllowedPurposes, "remix") {
		t.Fatalf("withdrawal failed: %+v", change)
	}
	checkOpen("remix", false, 0)
	expect(403, authorize("remix", member), nil)
	for _, purpose := range []string{"browse", "production", "download"} {
		var auth domain.AssetAuthorization
		expect(200, authorize(purpose, member), &auth)
		if auth.AssetVersionID != version || auth.Purpose != purpose || auth.Revision != 3 || auth.Title != "内部图" {
			t.Fatalf("invalid %s authorization: %+v", purpose, auth)
		}
	}
	expect(409, set("remix", "open", 2, owner), nil)
	var audit struct{ Items []domain.PolicyEvent }
	expect(200, call("GET", base+"/policy/audit", "", owner), &audit)
	if len(audit.Items) != 3 {
		t.Fatalf("want three audit events, got %+v", audit.Items)
	}
	for idx, decision := range []string{"withdraw", "open", "approve"} {
		event := audit.Items[idx]
		purpose := []string{"remix", "remix", "download"}[idx]
		if event.Decision != decision || event.Purpose != purpose || event.ActorID != ownerID || event.AssetVersionID != version || event.CreatedAt.IsZero() || event.Revision != int64(3-idx) {
			t.Fatalf("unexpected audit event %+v", event)
		}
	}
	expect(200, set("public_browse", "open", 3, owner), nil)
	attribution, err := policy.PublicAssetAttribution(ctx, workspace, ip, version)
	if err != nil || attribution.Credit != "作者署名" || attribution.Scope != "仅用于授权用途" {
		t.Fatalf("unexpected attribution: %+v (%v)", attribution, err)
	}
	projection, err := json.Marshal(attribution)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(projection, &fields); err != nil || len(fields) != 2 {
		t.Fatalf("public projection exposes additional fields: %s", projection)
	}
	expect(401, call("GET", base+"/policy/audit", "", nil), nil)
	expect(403, call("GET", base+"/policy/audit", "", other), nil)
	expect(403, call("GET", strings.Replace(base, workspace, otherWorkspace, 1)+"/policy/audit", "", other), nil)
	expect(200, set("public_browse", "withdraw", 4, owner), nil)
	if _, err := policy.PublicAssetAttribution(ctx, workspace, ip, version); !errors.Is(err, creation.ErrAttributionNotFound) {
		t.Fatalf("attribution survived withdrawal: %v", err)
	}
	// Two decisions against the same snapshot commit only one new audit row.
	start := make(chan struct{})
	results := make(chan int, 2)
	for _, purpose := range []string{"publish", "remix"} {
		go func() { <-start; results <- set(purpose, "open", 5, owner).Code }()
	}
	close(start)
	codes := []int{<-results, <-results}
	slices.Sort(codes)
	if !slices.Equal(codes, []int{200, 409}) {
		t.Fatalf("concurrent decisions: %v", codes)
	}
	expect(200, call("GET", base+"/policy/audit", "", owner), &audit)
	if len(audit.Items) != 6 || audit.Items[0].Revision != 6 {
		t.Fatalf("unexpected audit after conflict: %+v", audit.Items)
	}
	t.Run("withdrawal replay", func(t *testing.T) {
		readerDB, err := postgres.Open(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer readerDB.Close()
		readerPool := readerDB.Pool
		reader := creation.New(readerPool, accounts, nil)
		read := func(workspaceID string, after int64, limit int) []creation.AssetWithdrawal {
			t.Helper()
			page, err := reader.ReadAssetWithdrawals(ctx, workspaceID, after, limit)
			if err != nil {
				t.Fatal(err)
			}
			return page
		}
		first := creation.AssetWithdrawal{Cursor: 1, WorkspaceID: workspace, IPID: ip, AssetVersionID: version, Revision: 3, Purpose: "remix"}
		second := creation.AssetWithdrawal{Cursor: 2, WorkspaceID: workspace, IPID: ip, AssetVersionID: version, Revision: 5, Purpose: "public_browse"}
		if page := read(workspace, 0, 1); !slices.Equal(page, []creation.AssetWithdrawal{first}) {
			t.Fatalf("first withdrawal: %+v", page)
		}
		if page := read(workspace, 1, 8); !slices.Equal(page, []creation.AssetWithdrawal{second}) {
			t.Fatalf("resume after first withdrawal: %+v", page)
		}

		// The same IP and version identifiers in a different workspace have an independent cursor.
		exec("INSERT INTO studio_ips (workspace_id,id,title,owner_id) VALUES ($1,$2,'Other IP',$3)", otherWorkspace, ip, otherID)
		defer exec("DELETE FROM studio_ips WHERE workspace_id=$1", otherWorkspace)
		seedVersion(otherWorkspace, ip, version, otherID)
		otherPath := strings.Replace(base, workspace, otherWorkspace, 1) + "/policy"
		expect(200, call("PUT", otherPath, body("browse", "withdraw", 0), other), nil)
		otherEvent := creation.AssetWithdrawal{Cursor: 1, WorkspaceID: otherWorkspace, IPID: ip, AssetVersionID: version, Revision: 1, Purpose: "browse"}
		if page := read(otherWorkspace, 0, 8); !slices.Equal(page, []creation.AssetWithdrawal{otherEvent}) {
			t.Fatalf("unexpected foreign withdrawal: %+v", page)
		}

		const count = 8
		expected := map[string]bool{}
		paths := make([]string, 0, count)
		for range count {
			id := rand.Text()
			seedVersion(workspace, ip, id, ownerID)
			expected[id] = true
			paths = append(paths, strings.Replace(base, version, id, 1)+"/policy")
		}
		// Hold the writer lock while several independent versions are revoked. A
		// consumer can still finish its prior page without observing any partial writes.
		barrier, err := readerPool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer barrier.Rollback(ctx)
		if _, err = barrier.Exec(ctx, "SELECT id FROM workspaces WHERE id=$1 FOR NO KEY UPDATE", workspace); err != nil {
			t.Fatal(err)
		}
		ready := make(chan struct{}, count)
		finished := make(chan *httptest.ResponseRecorder, count)
		for _, path := range paths {
			go func() { ready <- struct{}{}; finished <- call("PUT", path, body("production", "withdraw", 0), owner) }()
		}
		for range count {
			<-ready
		}
		if page := read(workspace, 2, 1); len(page) != 0 {
			t.Fatalf("uncommitted withdrawals visible: %+v", page)
		}
		if err = barrier.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		cursor := int64(2)
		for range count {
			expect(200, <-finished, nil)
			page := read(workspace, cursor, 1)
			if len(page) != 1 {
				t.Fatalf("missed a committed withdrawal after %d: %+v", cursor, page)
			}
			event := page[0]
			if event.Cursor != cursor+1 || event.WorkspaceID != workspace || event.IPID != ip || event.Purpose != "production" || event.Revision != 1 || !expected[event.AssetVersionID] {
				t.Fatalf("unexpected withdrawal after %d: %+v", cursor, event)
			}
			if retry := read(workspace, cursor, 1); !slices.Equal(page, retry) {
				t.Fatalf("replay changed processing key: %+v / %+v", page, retry)
			}
			delete(expected, event.AssetVersionID)
			cursor = event.Cursor
		}
		if len(expected) != 0 || len(read(workspace, cursor, 1)) != 0 {
			t.Fatalf("incomplete replay: %+v", expected)
		}
		// Retain the source-side handoff after a source project is removed.
		exec("DELETE FROM studio_ips WHERE workspace_id=$1", otherWorkspace)
		if events := read(otherWorkspace, 0, 8); !slices.Equal(events, []creation.AssetWithdrawal{otherEvent}) {
			t.Fatalf("withdrawal history was lost: %+v", events)
		}
	})
	exec("DELETE FROM studio_ip_members WHERE workspace_id=$1 AND ip_id=$2 AND user_id=$3", workspace, ip, memberID)
	expect(403, authorize("production", member), nil)
	exec("UPDATE workspace_members SET revoked_at=now() WHERE workspace_id=$1 AND user_id=$2", workspace, ownerID)
	expect(403, call("GET", base+"/policy/audit", "", owner), nil)
	expect(403, set("publish", "open", 6, owner), nil)
}
