package creation_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/app"
	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/cos"
	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

type testAssetObject struct {
	version, mediaType string
	data               []byte
}

type testAssetBucket struct {
	ranges  []application.ByteRange
	reads   int
	mu      sync.Mutex
	objects map[string][]testAssetObject
}

func (b *testAssetBucket) PresignUpload(_ context.Context, u domain.AssetUpload) (string, map[string]string, error) {
	return "https://private.example.test/" + u.ObjectKey, map[string]string{"Content-Type": u.ContentType}, nil
}

func (b *testAssetBucket) put(key, version, mediaType string, data []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects[key] = append(b.objects[key], testAssetObject{version, mediaType, data})
}

func (b *testAssetBucket) Open(_ context.Context, key, version string) (application.StoredAsset, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reads++
	versions := b.objects[key]
	for i := len(versions) - 1; i >= 0; i-- {
		obj := versions[i]
		if version == "" || obj.version == version {
			return application.StoredAsset{Version: obj.version, ContentType: obj.mediaType, Size: int64(len(obj.data)), Body: io.NopCloser(bytes.NewReader(obj.data))}, nil
		}
	}
	return application.StoredAsset{}, application.ErrAssetObject
}

type assetFixture struct {
	t                                       *testing.T
	pool                                    *pgxpool.Pool
	router                                  http.Handler
	bucket                                  *testAssetBucket
	workspace, otherWorkspace, ip, memberID string
	owner, member, other                    *http.Cookie
	data                                    []byte
	file                                    domain.AssetFile
	rights                                  domain.AssetRights
}

func newAssetFixture(t *testing.T) *assetFixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for the PostgreSQL integration test")
	}
	db, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	pool := db.Pool
	f := &assetFixture{t: t, pool: pool, bucket: &testAssetBucket{objects: make(map[string][]testAssetObject)}, workspace: rand.Text(), otherWorkspace: rand.Text(), ip: rand.Text()}
	accounts := identity.New(pool, db.GORM, identity.Config{})
	f.router = app.New(pool, accounts, app.Options{AssetStorage: f.bucket})
	user := func(label string) (string, *http.Cookie) {
		email := label + "-" + f.workspace + "@example.test"
		const password = "Upload-integration-123"
		id, err := accounts.BootstrapAdmin(t.Context(), email, password)
		if err != nil {
			t.Fatal(err)
		}
		res := f.call(http.MethodPost, "/api/identity/sessions", map[string]string{"email": email, "password": password}, nil, 200)
		t.Cleanup(func() { f.exec("DELETE FROM accounts WHERE id=$1", id) })
		return id, res.Result().Cookies()[0]
	}
	var ownerID, otherID string
	ownerID, f.owner = user("owner")
	f.memberID, f.member = user("member")
	otherID, f.other = user("other")
	f.exec("INSERT INTO workspaces(id) VALUES($1),($2)", f.workspace, f.otherWorkspace)
	t.Cleanup(func() {
		f.exec("DELETE FROM studio_ips WHERE workspace_id=$1", f.workspace)
		f.exec("DELETE FROM workspace_members WHERE workspace_id IN ($1,$2)", f.workspace, f.otherWorkspace)
		f.exec("DELETE FROM workspaces WHERE id IN ($1,$2)", f.workspace, f.otherWorkspace)
	})
	f.exec("INSERT INTO workspace_members(workspace_id,user_id,role) VALUES($1,$3,'owner'),($1,$4,'member'),($2,$5,'owner')", f.workspace, f.otherWorkspace, ownerID, f.memberID, otherID)
	f.exec("INSERT INTO studio_ips(workspace_id,id,owner_id,title) VALUES($1,$2,$3,'pilot')", f.workspace, f.ip, ownerID)
	f.exec("INSERT INTO studio_ip_members(workspace_id,ip_id,user_id) VALUES($1,$2,$3)", f.workspace, f.ip, f.memberID)
	f.data, err = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jDXsAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(f.data)
	f.file = domain.AssetFile{Title: "角色参考.png", ContentType: "image/png", Size: int64(len(f.data)), SHA256: hex.EncodeToString(sum[:])}
	f.rights = domain.AssetRights{Source: "原创图稿", Credit: "制作组", Scope: "内部制作"}
	return f
}

func (f *assetFixture) exec(query string, args ...any) {
	f.t.Helper()
	// Testing cancels t.Context before running Cleanup.
	if _, err := f.pool.Exec(context.Background(), query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *assetFixture) base() string { return "/api/studio/workspaces/" + f.workspace + "/ips/" + f.ip }

func (f *assetFixture) call(method, path string, body any, actor *http.Cookie, status int) *httptest.ResponseRecorder {
	f.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	if actor != nil {
		req.AddCookie(actor)
	}
	res := httptest.NewRecorder()
	f.router.ServeHTTP(res, req)
	if res.Code != status {
		f.t.Fatalf("%s %s: got %d, want %d, body %s", method, path, res.Code, status, res.Body)
	}
	return res
}

func (f *assetFixture) begin() (application.UploadTicket, string) {
	f.t.Helper()
	res := f.call("POST", f.base()+"/asset-uploads", f.file, f.member, 201)
	var ticket application.UploadTicket
	if err := json.Unmarshal(res.Body.Bytes(), &ticket); err != nil {
		f.t.Fatal(err)
	}
	u, err := url.Parse(ticket.UploadURL)
	if err != nil || ticket.UploadID == "" || !ticket.ExpiresAt.After(time.Now()) {
		f.t.Fatalf("invalid upload ticket: %v", err)
	}
	return ticket, strings.TrimPrefix(u.Path, "/")
}

func TestUploadRegistration(t *testing.T) {
	f := newAssetFixture(t)
	begin := f.base() + "/asset-uploads"
	f.call("POST", begin, f.file, nil, 401)
	f.call("POST", begin, f.file, f.other, 403)
	oversize := f.file
	oversize.Size = application.MaxAssetSize + 1
	f.call("POST", begin, oversize, f.member, 400)
	unaccepted := f.file
	unaccepted.ContentType = "text/html"
	f.call("POST", begin, unaccepted, f.member, 400)
	ticket, key := f.begin()
	register := begin + "/" + ticket.UploadID + "/register"
	f.bucket.put("elsewhere/"+key, "v1", "image/png", f.data)
	f.call("POST", register, f.rights, f.member, 422)
	f.bucket.put(key, "v2", "image/png", append(slices.Clone(f.data), 0))
	f.call("POST", register, f.rights, f.member, 422)
	changed := slices.Clone(f.data)
	changed[len(changed)-1] ^= 1
	f.bucket.put(key, "v3", "image/png", changed)
	f.call("POST", register, f.rights, f.member, 422)
	f.bucket.put(key, "v4", "image/jpeg", f.data)
	f.call("POST", register, f.rights, f.member, 422)
	f.bucket.put(key, "null", "image/png", f.data)
	f.call("POST", register, f.rights, f.member, 422)
	f.bucket.put(key, "verified", "image/png", f.data)
	f.call("POST", register, f.rights, f.owner, 403)
	expired, expiredKey := f.begin()
	f.bucket.put(expiredKey, "v1", "image/png", f.data)
	f.exec("UPDATE studio_asset_uploads SET expires_at=now()-interval '1 second' WHERE id=$1", expired.UploadID)
	f.call("POST", begin+"/"+expired.UploadID+"/register", f.rights, f.member, 422)
	declared := f.file
	html := []byte("<html>not an image</html>")
	sum := sha256.Sum256(html)
	f.file.Size = int64(len(html))
	f.file.SHA256 = hex.EncodeToString(sum[:])
	spoof, spoofKey := f.begin()
	f.bucket.put(spoofKey, "v1", "image/png", html)
	f.call("POST", begin+"/"+spoof.UploadID+"/register", f.rights, f.member, 422)
	f.file = declared
	if res := f.call("GET", f.base()+"/assets", nil, f.member, 200); !strings.Contains(res.Body.String(), `"items":[]`) {
		t.Fatalf("unverified version was registered: %s", res.Body)
	}
	start := make(chan struct{})
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			<-start
			res := f.call("POST", register, f.rights, f.member, 201)
			var version domain.AssetVersion
			if err := json.Unmarshal(res.Body.Bytes(), &version); err != nil || version.ID != ticket.UploadID || version.AssetRights != f.rights {
				t.Errorf("unexpected registered version: %s", res.Body)
			}
		})
	}
	close(start)
	group.Wait()
	f.bucket.put(key, "replacement", "image/png", changed)
	res := f.call("GET", f.base()+"/assets/"+ticket.UploadID+"/content", nil, f.member, 200)
	if !bytes.Equal(res.Body.Bytes(), f.data) {
		t.Fatal("stored version was replaced")
	}
	f.call("POST", register, f.rights, f.member, 201)
	different := f.rights
	different.Credit = "changed"
	f.call("POST", register, different, f.member, 409)
}

func TestAssetIsolation(t *testing.T) {
	f := newAssetFixture(t)
	ticket, key := f.begin()
	f.bucket.put(key, "immutable", "image/png", f.data)
	f.call("POST", f.base()+"/asset-uploads/"+ticket.UploadID+"/register", f.rights, f.member, 201)
	list := f.base() + "/assets"
	detail := list + "/" + ticket.UploadID
	content := detail + "/content"
	download := content + "?purpose=download"
	f.call("GET", list, nil, f.member, 200)
	f.call("GET", detail, nil, f.member, 200)
	if res := f.call("GET", content, nil, f.member, 200); res.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(res.Header().Get("Cache-Control"), "no-store") || !bytes.Equal(res.Body.Bytes(), f.data) {
		t.Fatal("invalid private preview")
	}
	f.call("GET", download, nil, f.owner, 403)
	f.exec("UPDATE studio_asset_policies SET allowed_purposes=array_append(allowed_purposes,'download') WHERE workspace_id=$1 AND ip_id=$2 AND asset_version_id=$3", f.workspace, f.ip, ticket.UploadID)
	if res := f.call("GET", download, nil, f.member, 200); !strings.HasPrefix(res.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatal("missing download disposition")
	}
	for _, path := range []string{list, detail, content, download} {
		f.call("GET", path, nil, nil, 401)
		f.call("GET", path, nil, f.other, 403)
		f.call("GET", strings.Replace(path, f.workspace, f.otherWorkspace, 1), nil, f.other, 403)
	}
	f.exec("DELETE FROM studio_ip_members WHERE workspace_id=$1 AND ip_id=$2 AND user_id=$3", f.workspace, f.ip, f.memberID)
	for _, path := range []string{list, detail, content, download} {
		res := f.call("GET", path, nil, f.member, 403)
		if strings.Contains(res.Body.String(), f.rights.Source) || strings.Contains(res.Body.String(), ticket.UploadID) {
			t.Fatal("denied response leaked metadata")
		}
	}
	f.call("POST", f.base()+"/asset-uploads", f.file, f.member, 403)
	f.exec("INSERT INTO studio_ip_members(workspace_id,ip_id,user_id) VALUES($1,$2,$3)", f.workspace, f.ip, f.memberID)
	f.exec("UPDATE studio_asset_policies SET allowed_purposes=ARRAY['production'] WHERE workspace_id=$1 AND ip_id=$2 AND asset_version_id=$3", f.workspace, f.ip, ticket.UploadID)
	if res := f.call("GET", list, nil, f.member, 200); strings.Contains(res.Body.String(), ticket.UploadID) {
		t.Fatal("withdrawn browse metadata visible")
	}
	f.call("GET", detail, nil, f.member, 403)
	f.call("GET", detail, nil, f.owner, 200)
	f.call("GET", content, nil, f.owner, 403)
	f.call("GET", download, nil, f.member, 403)
}

func TestAssetCOSUploadSignature(t *testing.T) {
	s, err := cos.NewStorage("https://studio-1250000000.cos.ap-guangzhou.myqcloud.com", "fixture-id", "fixture-secret", "fixture-session")
	if err != nil {
		t.Fatal(err)
	}
	const key = "studio/workspace/ip/file"
	raw, headers, err := s.PresignUpload(t.Context(), domain.AssetUpload{ObjectKey: key, ExpiresAt: time.Now().Add(time.Minute), AssetFile: domain.AssetFile{Size: 100, ContentType: "image/png"}})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	signed := strings.Split(u.Query().Get("q-header-list"), ";")
	if u.Path != "/"+key || u.Query().Get("x-cos-security-token") != "fixture-session" || headers["Content-Type"] != "image/png" || headers["x-cos-acl"] != "private" {
		t.Fatal("incorrect scoped PUT credential")
	}
	for _, name := range []string{"content-length", "content-type", "host", "x-cos-acl"} {
		if !slices.Contains(signed, name) {
			t.Errorf("expected %s in signed headers %v", name, signed)
		}
	}
}
