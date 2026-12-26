package agent_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/agent/adapter/milvus"
	pg "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/knowledge"
	"github.com/StephenQiu30/apelles/backend/internal/agent/application/knowledge"
	"github.com/StephenQiu30/apelles/backend/internal/creation"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/infra/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ragVectors struct {
	rows    map[string][]knowledge.VectorHit
	inject  []knowledge.VectorHit
	failKey string
	down    bool
}

func (v *ragVectors) Replace(_ context.Context, j knowledge.IndexJob, _ string, chunks []string) error {
	key := knowledge.IndexKey(j.IndexVersion)
	if key == v.failKey || v.down {
		return errors.New("index offline")
	}
	v.rows[key] = []knowledge.VectorHit{{Key: key, Locator: "chunk:1"}}
	return nil
}
func (v *ragVectors) Remove(_ context.Context, j knowledge.IndexJob) error {
	delete(v.rows, knowledge.IndexKey(j.IndexVersion))
	return nil
}
func (v *ragVectors) Search(_ context.Context, _, _ string, keys []string, _ string) ([]knowledge.VectorHit, error) {
	if v.down {
		return nil, knowledge.ErrEvidenceUnavailable
	}
	out := append([]knowledge.VectorHit{}, v.inject...)
	for _, key := range keys {
		out = append(out, v.rows[key]...)
	}
	return out, nil
}

type measuredVectors struct {
	knowledge.ProductionVectors
	recall time.Duration
}

func (v *measuredVectors) Search(ctx context.Context, ws, ip string, keys []string, q string) ([]knowledge.VectorHit, error) {
	start := time.Now()
	defer func() { v.recall = time.Since(start) }()
	return v.ProductionVectors.Search(ctx, ws, ip, keys, q)
}

type ragFixture struct {
	measured *measuredVectors
	t        *testing.T
	pool     *pgxpool.Pool
	rag      *knowledge.ProductionRAG
	vec      *ragVectors
	scope    knowledge.ProductionScope
	source   *creation.Module
}

func ragSetup(t *testing.T, real bool) *ragFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("isolated PostgreSQL TEST_DATABASE_URL required")
	}
	var vectors knowledge.ProductionVectors
	fake := &ragVectors{rows: map[string][]knowledge.VectorHit{}}
	if real {
		endpoint := os.Getenv("TEST_MILVUS_URL")
		if endpoint == "" {
			t.Skip("isolated TEST_MILVUS_URL required")
		}
		vectors = milvus.New(endpoint, os.Getenv("TEST_MILVUS_TOKEN"))
	} else {
		vectors = fake
	}
	admin, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	schema := "rag_" + strings.ToLower(rand.Text())
	qSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+qSchema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+qSchema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = qSchema
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := postgres.FromPool(pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	sql, err := os.ReadFile("../../schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), string(sql)); err != nil {
		t.Fatal(err)
	}
	accounts := identity.New(pool, db.GORM, identity.Config{})
	source := creation.New(pool, accounts, nil)
	measured := &measuredVectors{ProductionVectors: vectors}
	f := &ragFixture{measured: measured, t: t, pool: pool, rag: knowledge.NewProductionRAG(source, pg.IndexJobs{Pool: pool}, measured), scope: knowledge.ProductionScope{WorkspaceID: schema, UserID: "owner", IPID: "ip"}, vec: fake, source: source}
	f.exec(`INSERT INTO accounts(id,email,password_hash) VALUES ('owner','owner@example.test','unused'),('guest','guest@example.test','unused'),('other','other@example.test','unused')`)
	f.exec("INSERT INTO workspaces VALUES ($1),('elsewhere')", schema)
	f.exec("INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ($1,'owner','owner'),($1,'guest','member'),('elsewhere','other','owner')", schema)
	f.exec("INSERT INTO studio_ips(workspace_id,id,title,owner_id) VALUES ($1,'ip','潮间站','owner'),('elsewhere','ip','同名异工作区','other')", schema)
	f.exec("INSERT INTO studio_ip_members(workspace_id,ip_id,user_id) VALUES ($1,'ip','guest')", schema)
	f.canon("character", "character-1", "阿澜", "角色阿澜，别名澜舟。")
	f.canon("internal", "secret-1", "限定手稿", "仅内部可见的限定手稿 INTERNAL_MARKER。")
	f.exec("INSERT INTO studio_works(id,workspace_id,ip_id,title) VALUES ('episode',$1,'ip','前集')", schema)
	f.exec(`INSERT INTO studio_script_versions(work_id,id,number,scenes,created_by) VALUES ('episode','episode-1',1,'[{"id":"scene","title":"前集","action":"澜舟在前集找到潮汐灯塔。"}]','owner')`)
	f.exec("UPDATE studio_works SET current_script_id='episode-1' WHERE id='episode'")
	for _, purpose := range []string{"production", "remix", "public_browse"} {
		f.grant("episode", "episode-1", purpose, true)
	}
	if real {
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			refs, err := source.IndexManifest(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			for _, key := range refs {
				if err := vectors.Remove(ctx, knowledge.IndexJob{IndexVersion: key, Config: knowledge.IndexConfig}); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	return f
}
func (f *ragFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}
func (f *ragFixture) canon(id, version, title, text string) {
	f.t.Helper()
	f.exec("INSERT INTO studio_canons(id,workspace_id,ip_id,kind,title) VALUES($1,$2,'ip','character',$3) ON CONFLICT DO NOTHING", id, f.scope.WorkspaceID, title)
	f.exec("INSERT INTO studio_canon_versions(canon_id,id,number,content,created_by) SELECT $1,$2,count(*)+1,$3,'owner' FROM studio_canon_versions WHERE canon_id=$1", id, version, text)
	f.exec("INSERT INTO studio_canon_approvals(canon_id,version_id,approved_by) VALUES($1,$2,'owner')", id, version)
	f.exec("UPDATE studio_canons SET current_version_id=$2 WHERE id=$1", id, version)
}
func (f *ragFixture) grant(src, ver, purpose string, grant bool) {
	f.t.Helper()
	if err := f.rag.Grant(f.t.Context(), f.scope, src, ver, purpose, grant); err != nil {
		f.t.Fatal(err)
	}
}
func (f *ragFixture) sync() {
	f.t.Helper()
	ctx := f.t.Context()
	if err := f.rag.Reconcile(ctx); err != nil {
		f.t.Fatal(err)
	}
	for range 20 {
		found, err := f.rag.ProcessNext(ctx)
		if err != nil {
			f.t.Fatal(err)
		}
		if !found {
			return
		}
	}
	f.t.Fatal("index did not drain")
}
func (f *ragFixture) key(src, ver string) string {
	return knowledge.IndexKey(creation.IndexVersion{WorkspaceID: f.scope.WorkspaceID, IPID: f.scope.IPID, SourceID: src, SourceVersionID: ver})
}
func (f *ragFixture) search(purpose, query string) knowledge.EvidenceResult {
	f.t.Helper()
	s := f.scope
	s.Purpose = purpose
	out, err := f.rag.Search(f.t.Context(), s, query)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}
func TestIndexRecovery(t *testing.T) {
	f := ragSetup(t, false)
	ctx := t.Context()
	f.vec.failKey = f.key("character", "character-1")
	f.sync()
	f.sync()
	if out := f.search("production", "潮汐灯塔"); len(out.Evidence) != 1 || out.Evidence[0].SourceVersionID != "episode-1" {
		t.Fatal(out)
	}
	if out := f.search("production", "阿澜"); out.State != "failed" {
		t.Fatal(out)
	}
	if err := f.rag.Retry(ctx, f.scope, "character", "character-1"); err != nil {
		t.Fatal(err)
	}
	f.vec.failKey = ""
	f.sync()
	if out := f.search("production", "阿澜"); out.State != "ready" || len(out.Evidence) != 1 {
		t.Fatal(out)
	}
	var n int
	if err := f.pool.QueryRow(ctx, "SELECT count(*) FROM production_evidence_indexes").Scan(&n); err != nil || n != 3 {
		t.Fatalf("jobs %d %v", n, err)
	}
}
func TestRetrievalIsolation(t *testing.T) {
	f := ragSetup(t, false)
	f.sync()
	ctx := t.Context()
	f.vec.inject = []knowledge.VectorHit{{Key: f.key("internal", "secret-1"), Locator: "chunk:1"}, {Key: "foreign", Locator: "chunk:1"}}
	if out := f.search("remix", "限定手稿"); len(out.Evidence) != 0 {
		t.Fatal(out)
	}
	if out := f.search("remix", "潮汐灯塔"); len(out.Evidence) != 1 {
		t.Fatal(out)
	}
	foreign := f.scope
	foreign.WorkspaceID = "elsewhere"
	if _, err := f.rag.Search(ctx, foreign, "限定手稿"); !errors.Is(err, knowledge.ErrEvidenceDenied) {
		t.Fatal(err)
	}
	forged := f.scope
	forged.WorkID = "other-work"
	if _, err := f.rag.Search(ctx, forged, "前集"); !errors.Is(err, knowledge.ErrEvidenceDenied) {
		t.Fatal(err)
	}
}
func TestEvidenceStates(t *testing.T) {
	f := ragSetup(t, false)
	if out := f.search("production", "别名"); out.State != "not_ready" {
		t.Fatal(out)
	}
	f.canon("character", "character-2", "阿澜", "阿澜又名月舟。")
	f.sync()
	if out := f.search("production", "阿澜"); out.State != "conflict" || len(out.Evidence) != 2 {
		t.Fatal(out)
	}
	if out := f.search("production", "虚空黑洞"); out.State != "no_match" {
		t.Fatal(out)
	}
	f.vec.down = true
	if out, err := f.rag.Search(t.Context(), f.scope, "阿澜"); out.State != "failed" || !errors.Is(err, knowledge.ErrEvidenceUnavailable) {
		t.Fatal(out, err)
	}
}
func TestStaleIndexWithdrawal(t *testing.T) {
	f := ragSetup(t, false)
	f.sync()
	result := f.search("production", "限定手稿")
	if len(result.Evidence) != 1 {
		t.Fatal(result)
	}
	pin := result.Evidence[0].EvidencePin
	f.grant(pin.SourceID, pin.SourceVersionID, "production", false)
	if len(f.vec.rows[f.key(pin.SourceID, pin.SourceVersionID)]) == 0 {
		t.Fatal("fixture must retain stale candidates")
	}
	if _, err := f.rag.Read(t.Context(), f.scope, pin); !errors.Is(err, knowledge.ErrEvidenceDenied) {
		t.Fatal(err)
	}
	if result = f.search("production", "限定手稿"); len(result.Evidence) != 0 {
		t.Fatal(result)
	}
	member := f.scope
	member.UserID = "guest"
	f.exec("DELETE FROM studio_ip_members WHERE user_id='guest'")
	if _, err := f.rag.Read(t.Context(), member, knowledge.EvidencePin{SourceID: "episode", SourceVersionID: "episode-1", Locator: "chunk:1"}); !errors.Is(err, knowledge.ErrEvidenceDenied) {
		t.Fatal(err)
	}
}
func TestReconcile(t *testing.T) {
	f := ragSetup(t, false)
	f.sync()
	f.grant("internal", "secret-1", "production", false)
	f.sync()
	if _, ok := f.vec.rows[f.key("internal", "secret-1")]; ok {
		t.Fatal("withdrawn key retained")
	}
}
func TestProductionRAGEval(t *testing.T) {
	evalCases(t, false)
}
func TestMilvusProductionRAGEval(t *testing.T) { evalCases(t, true) }
func evalCases(t *testing.T, real bool) {
	f := ragSetup(t, real)
	indexStart := time.Now()
	f.sync()
	indexTime := time.Since(indexStart)
	raw, err := os.ReadFile("../testdata/production_rag_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Query, Purpose, Version, Locator string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Purpose+"-"+c.Query, func(t *testing.T) {
			start := time.Now()
			f.measured.recall = 0
			result := f.search(c.Purpose, c.Query)
			elapsed := time.Since(start)
			versions := []string{}
			hit := false
			for _, item := range result.Evidence {
				versions = append(versions, item.SourceVersionID)
				if item.SourceVersionID == c.Version && item.Locator == c.Locator {
					hit = true
				}
				if c.Purpose != "production" && strings.Contains(item.Excerpt, "INTERNAL_MARKER") {
					t.Fatal("private evidence")
				}
			}
			if c.Version == "" {
				hit = len(versions) == 0 && result.State == "no_match"
			}
			t.Logf("realMilvus=%t config=%s expected=%q/%q actual=%v hit=%t state=%s indexing=%s recall=%s authorizeAndProject=%s queryTotal=%s", real, knowledge.IndexConfig, c.Version, c.Locator, versions, hit, result.State, indexTime, f.measured.recall, elapsed-f.measured.recall, elapsed)
			if !hit {
				t.Fail()
			}
		})
	}
}

// TestMilvusIndexRecoveryAndWithdrawal leaves one successful vector write outside
// a rolled-back PG transaction, then retries that exact immutable version.
func TestMilvusIndexRecoveryAndWithdrawal(t *testing.T) {
	f := ragSetup(t, true)
	ctx := t.Context()
	vectors := milvus.New(os.Getenv("TEST_MILVUS_URL"), os.Getenv("TEST_MILVUS_TOKEN"))
	jobs := pg.IndexJobs{Pool: f.pool}
	if err := f.rag.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var interrupted knowledge.IndexJob
	crash, cancel := context.WithCancel(ctx)
	defer cancel()
	_, err := jobs.Next(crash, func(jobCtx context.Context, job knowledge.IndexJob) error {
		title, body, err := f.source.IndexSource(jobCtx, job.WorkspaceID, job.IPID, job.SourceID, job.SourceVersionID)
		if err != nil {
			return err
		}
		if err = vectors.Replace(jobCtx, job, title, []string{body}); err != nil {
			return err
		}
		interrupted = job
		cancel()
		return context.Canceled
	})
	if err == nil || interrupted.SourceID == "" {
		t.Fatalf("interruption not reproduced: %v", err)
	}
	f.sync()
	states, err := jobs.States(ctx, f.scope)
	if err != nil || states[knowledge.IndexKey(interrupted.IndexVersion)] != "ready" {
		t.Fatal(states, err)
	}
	result := f.search("production", "限定手稿")
	if len(result.Evidence) != 1 {
		t.Fatal(result)
	}
	pin := result.Evidence[0].EvidencePin
	key := f.key(pin.SourceID, pin.SourceVersionID)
	f.grant(pin.SourceID, pin.SourceVersionID, "production", false)
	// Confirm the search engine still holds the stale candidate before cleanup.
	hits, err := vectors.Search(ctx, f.scope.WorkspaceID, f.scope.IPID, []string{key}, "限定手稿")
	if err != nil || len(hits) != 1 {
		t.Fatalf("raw stale candidate count %d, %v", len(hits), err)
	}
	if out := f.search("production", "限定手稿"); len(out.Evidence) > 0 {
		t.Fatal("stale evidence visible")
	}
	if _, err := f.rag.Read(ctx, f.scope, pin); !errors.Is(err, knowledge.ErrEvidenceDenied) {
		t.Fatal(err)
	}
	f.sync()
	hits, err = vectors.Search(ctx, f.scope.WorkspaceID, f.scope.IPID, []string{key}, "限定手稿")
	if err != nil || len(hits) != 0 {
		t.Fatalf("raw candidate count after cleanup %d, %v", len(hits), err)
	}
}

func TestPublishedAndRemixEvidenceScope(t *testing.T) {
	f := ragSetup(t, false)
	ctx := t.Context()
	f.exec(`INSERT INTO studio_storyboard_versions(work_id,id,number,script_version_id,shots,created_by) VALUES('episode','board',1,'episode-1','[]','owner')`)
	f.exec(`INSERT INTO studio_renders(work_id,id,board_id,reviewer_id,asset_ids,status) VALUES('episode','render','board','owner','{}','ready')`)
	f.exec(`INSERT INTO studio_releases(work_id,render_id,title,intro,breakdown,remix_rules,publisher_id,withdrawal_cursor) VALUES('episode','render','前集','样本','样本','开放共创','owner',0)`)
	f.sync()
	public, err := f.rag.PublishedScope(ctx, "episode", "", "public_browse")
	if err != nil {
		t.Fatal(err)
	}
	guest, err := f.rag.PublishedScope(ctx, "episode", "other", "remix")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.rag.PublishedScope(ctx, "episode", "", "remix"); !errors.Is(err, knowledge.ErrEvidenceDenied) {
		t.Fatal(err)
	}
	if _, err := f.rag.PublishedScope(ctx, "episode", "other", "production"); !errors.Is(err, knowledge.ErrEvidenceDenied) {
		t.Fatal(err)
	}
	for _, scope := range []knowledge.ProductionScope{public, guest} {
		result, err := f.rag.Search(ctx, scope, "潮汐灯塔")
		if err != nil || len(result.Evidence) != 1 {
			t.Fatal(result, err)
		}
		if _, err = f.rag.Read(ctx, scope, knowledge.EvidencePin{SourceID: "internal", SourceVersionID: "secret-1", Locator: "chunk:1"}); !errors.Is(err, knowledge.ErrEvidenceDenied) {
			t.Fatal("internal text accessible", err)
		}
	}
	pin := knowledge.EvidencePin{SourceID: "episode", SourceVersionID: "episode-1", Locator: "chunk:1"}
	f.grant("episode", "episode-1", "remix", false)
	if _, err = f.rag.Read(ctx, guest, pin); !errors.Is(err, knowledge.ErrEvidenceDenied) {
		t.Fatal("remix grant withdrawal", err)
	}
	if _, err = f.rag.Read(ctx, public, pin); err != nil {
		t.Fatal("independent public grant", err)
	}
	f.exec("UPDATE studio_releases SET active=false WHERE work_id='episode'")
	if _, err = f.rag.Read(ctx, public, pin); !errors.Is(err, knowledge.ErrEvidenceDenied) {
		t.Fatal("release withdrawal", err)
	}
}
