package creation_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/http/studio"
	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/postgres"
	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/remotion"
	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

func (b *testAssetBucket) SaveArtifact(ctx context.Context, key string, r io.Reader, size int64) (string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	if int64(len(data)) != size {
		return "", io.ErrUnexpectedEOF
	}
	b.put(key, "immutable-render", "video/mp4", data)
	return "immutable-render", nil
}

type reviewedEpisode struct {
	*episodeFixture
	board   domain.StoryboardVersion
	assets  []string
	renders string
}

func preparedEpisode(t *testing.T) *reviewedEpisode {
	return prepareIPEpisode(newEpisodeFixture(t))
}
func prepareIPEpisode(e *episodeFixture) *reviewedEpisode {
	plans := pilotPlans()
	for i := range plans {
		plans[i].DurationMS = 1000
	}
	b := e.saveBoard("", e.script.ID, plans)
	image := e.registerMedia("画稿.png", "image/png", e.data)
	audio := e.registerMedia("对白.wav", "audio/wav", pilotWAV())
	for i := range b.Shots {
		shot := b.Shots[i]
		visual := e.candidate(shot, "visual", image)
		voice := e.candidate(shot, "audio", audio)
		b = e.adopt(shot, visual.ID, voice.ID, e.script.Scenes[i].Dialogue)
	}
	return &reviewedEpisode{e, b, []string{image, audio}, e.base() + "/works/" + e.work.ID + "/renders"}
}
func (e *reviewedEpisode) freeze() domain.RenderJob {
	return productionResponse[domain.RenderJob](e.t, e.call("POST", e.renders, studio.ReviewRequest{BoardID: e.board.ID}, e.owner, 202))
}
func (e *reviewedEpisode) openPublic() {
	for _, id := range e.assets {
		for i, purpose := range []string{"public_browse", "publish"} {
			e.call("PUT", e.base()+"/assets/"+id+"/policy", map[string]any{"purpose": purpose, "decision": "open", "expectedRevision": i}, e.owner, 200)
		}
	}
}
func TestRenderRecovery(t *testing.T) {
	e := preparedEpisode(t)
	ctx := t.Context()
	j := e.freeze()
	e.call("POST", e.renders, studio.ReviewRequest{BoardID: e.board.ID}, e.member, 403)
	if e.freeze().ID != j.ID {
		t.Fatal("duplicate job")
	}
	store := postgres.NewStore(e.pool)
	old, err := store.ClaimRender(ctx)
	if err != nil || old == nil || old.JobID != j.ID {
		t.Fatalf("claim %v %v", old, err)
	}
	e.exec("UPDATE studio_renders SET started_at=now()-interval '7 minutes' WHERE id=$1", j.ID)
	retry, err := store.ClaimRender(ctx)
	if err != nil || retry.Token == old.Token {
		t.Fatalf("recovery %v", err)
	}
	if err := store.FinishRender(ctx, *old, "obsolete", "old-version", 3); err != nil {
		t.Fatal(err)
	}
	if e.read().Work.CurrentBoardID != e.board.ID {
		t.Fatal("changed draft")
	}
	if err := store.FinishRender(ctx, *retry, "", "", 0); err != nil {
		t.Fatal(err)
	}
	if e.freeze().ID != j.ID {
		t.Fatal("retry created a second export")
	}
	job, err := store.ClaimRender(ctx)
	if err != nil || job == nil {
		t.Fatal(err)
	}
	b := e.read().Board
	plans := []domain.ShotPlan{b.Shots[1].ShotPlan, b.Shots[0].ShotPlan}
	latest := e.saveBoard(b.ID, b.ScriptVersionID, plans)
	if err = store.FinishRender(ctx, *job, "key", "version", 3); err != nil {
		t.Fatal(err)
	}
	e.bucket.put("key", "version", "video/mp4", []byte("old"))
	if e.read().Work.CurrentBoardID != latest.ID {
		t.Fatal("late completion replaced current board")
	}
	e.call("GET", e.renders+"/"+j.ID+"/media", nil, e.owner, 200)
	e.call("POST", e.renders+"/"+j.ID+"/publication", publicationRequest("", domain.ReleaseCopy{Intro: "说明", Breakdown: "分镜"}), e.owner, 409)
}
func TestPublicationWithdrawal(t *testing.T) {
	e := preparedEpisode(t)
	j := e.freeze()
	store := postgres.NewStore(e.pool)
	a, err := store.ClaimRender(t.Context())
	if err != nil || a == nil {
		t.Fatal(err)
	}
	testData := reviewedFilm(t)
	e.bucket.put("verified", "v", "video/mp4", testData)
	if err = store.FinishRender(t.Context(), *a, "verified", "v", int64(len(testData))); err != nil {
		t.Fatal(err)
	}
	path := e.renders + "/" + j.ID + "/publication"
	copy := publicationRequest("", domain.ReleaseCopy{Intro: "介绍", Breakdown: "拆解"})
	e.call("POST", path, copy, e.owner, 409)
	e.openPublic()
	v := productionResponse[studio.PublishedVersion](t, e.call("POST", path, copy, e.owner, 201))
	public := "/api/works/" + e.work.ID
	p := productionResponse[domain.Release](t, e.call("GET", public, nil, nil, 200))
	if p.Version != v.Version || len(p.Credits) != 1 || len(p.Transcript) != 2 {
		t.Fatalf("unsafe or incomplete projection: %+v", p)
	}
	r := httptest.NewRequest("GET", p.MediaURL, nil)
	r.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, r)
	if rec.Code != 206 || !bytes.Equal(rec.Body.Bytes(), testData[2:6]) {
		t.Fatalf("range %d %q", rec.Code, rec.Body.String())
	}
	e.call("PUT", e.base()+"/assets/"+e.assets[0]+"/policy", map[string]any{"purpose": "publish", "decision": "withdraw", "expectedRevision": 2}, e.owner, 200)
	e.call("GET", public, nil, nil, 404)
	e.call("GET", p.MediaURL, nil, nil, 404)
	e.call("PUT", e.base()+"/assets/"+e.assets[0]+"/policy", map[string]any{"purpose": "publish", "decision": "open", "expectedRevision": 3}, e.owner, 200)
	e.call("GET", public, nil, nil, 404)
	copy.ExpectedReleaseID = &v.Version
	newVersion := productionResponse[studio.PublishedVersion](t, e.call("POST", path, copy, e.owner, 201))
	e.call("GET", p.MediaURL, nil, nil, 404)
	e.call("DELETE", e.base()+"/works/"+e.work.ID+"/publication", studio.WithdrawRequest{ExpectedReleaseID: newVersion.Version, Reason: "试点结束"}, e.owner, 204)
	e.call("GET", public, nil, nil, 404)
}
func TestRenderSnapshot(t *testing.T) {
	runtimeDir := os.Getenv("STUDIO_RENDER_RUNTIME")
	if runtimeDir == "" {
		t.Skip("set STUDIO_RENDER_RUNTIME to run the official renderer")
	}
	e := preparedEpisode(t)
	j := e.freeze()
	service := application.NewDelivery(postgres.NewStore(e.pool), e.bucket, remotion.Renderer{Directory: runtimeDir, Browser: os.Getenv("STUDIO_RENDER_BROWSER")})
	ran, err := service.ProcessNext(t.Context())
	if !ran || err != nil {
		t.Fatalf("render: %v", err)
	}
	r := e.call("GET", e.renders+"/"+j.ID+"/media", nil, e.member, 200)
	if !bytes.Contains(r.Body.Bytes()[:32], []byte("ftyp")) {
		t.Fatal("missing MP4 container")
	}
	path := filepath.Join(t.TempDir(), "sample.mp4")
	if err = os.WriteFile(path, r.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "stream=codec_name,duration", "-of", "json", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Streams []struct {
			Codec    string `json:"codec_name"`
			Duration string `json:"duration"`
		}
	}
	if err = json.Unmarshal(out, &info); err != nil || len(info.Streams) != 2 || info.Streams[0].Codec != "h264" || info.Streams[0].Duration != "2.000000" || info.Streams[1].Codec != "aac" {
		t.Fatalf("unexpected streams %s", out)
	}
}

func (b *testAssetBucket) OpenRange(_ context.Context, ref domain.AssetObject, span application.ByteRange) (application.StoredAsset, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.objects[ref.Key] {
		if o.version != ref.Version {
			continue
		}
		if int64(len(o.data)) != ref.Size || span.First < 0 || span.Last >= ref.Size {
			return application.StoredAsset{}, application.ErrAssetObject
		}
		b.ranges = append(b.ranges, span)
		return application.StoredAsset{Version: o.version, ContentType: o.mediaType, Size: span.Length(), Body: io.NopCloser(bytes.NewReader(o.data[span.First : span.Last+1]))}, nil
	}
	return application.StoredAsset{}, application.ErrAssetObject
}
func TestRenderMediaRanges(t *testing.T) {
	e := preparedEpisode(t)
	j := e.freeze()
	store := postgres.NewStore(e.pool)
	a, err := store.ClaimRender(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	e.bucket.put("range-key", "range-version", "video/mp4", []byte("0123456789"))
	if err := store.FinishRender(t.Context(), *a, "range-key", "range-version", 10); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		request    string
		status     int
		body, span string
	}{
		{"bytes=2-4", 206, "234", "bytes 2-4/10"}, {"bytes=-3", 206, "789", "bytes 7-9/10"}, {"bytes=7-", 206, "789", "bytes 7-9/10"},
		{"bytes=5-9999999999999999999999999", 206, "56789", "bytes 5-9/10"},
		{"bytes=99-", 416, "", "bytes */10"}, {"bytes=4-2", 416, "", "bytes */10"}, {"bytes=-0", 416, "", "bytes */10"},
		{"bytes=0-1,4-5", 200, "0123456789", ""}, {"items=2-3", 200, "0123456789", ""}, {"", 200, "0123456789", ""},
	} {
		r := httptest.NewRequest("GET", e.renders+"/"+j.ID+"/media", nil)
		r.AddCookie(e.member)
		r.Header.Set("Range", tc.request)
		before := len(e.bucket.ranges)
		fullBefore := e.bucket.reads
		w := httptest.NewRecorder()
		e.router.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Content-Range") != tc.span || w.Body.String() != tc.body {
			t.Fatalf("range %q: %d %s %q", tc.request, w.Code, w.Header().Get("Content-Range"), w.Body.String())
		}
		if tc.status == 206 && (len(e.bucket.ranges) != before+1 || e.bucket.reads != fullBefore || e.bucket.ranges[before].ContentRange(10) != tc.span) {
			t.Fatalf("wrong storage fetch: %s", tc.request)
		}
		if tc.status == 416 && (len(e.bucket.ranges) != before || e.bucket.reads != fullBefore) {
			t.Fatalf("storage fetch for rejected range: %s", tc.request)
		}
	}
}

func TestRenderNonBlocking(t *testing.T) {
	e := preparedEpisode(t)
	review := studio.ReviewRequest{BoardID: e.board.ID, Notes: map[string]string{e.board.Shots[0].ID: "保留海面的远景"}}
	j := productionResponse[domain.RenderJob](t, e.call("POST", e.renders, review, e.owner, 202))
	store := postgres.NewStore(e.pool)
	a, err := store.ClaimRender(t.Context())
	if err != nil || a == nil {
		t.Fatal(err)
	}
	// Snapshot editing and reads use another request while the render lease is running.
	changes := append([]domain.Scene(nil), e.script.Scenes...)
	changes[0].Action = "上船"
	updated := e.saveScript(e.script.ID, changes)
	if e.read().Work.CurrentScriptID != updated.ID {
		t.Fatal("draft blocked by render")
	}
	jobs := productionResponse[[]domain.RenderJob](t, e.call("GET", e.renders, nil, e.member, 200))
	if len(jobs) != 1 || jobs[0].Status != "running" || jobs[0].Notes[e.board.Shots[0].ID] != review.Notes[e.board.Shots[0].ID] {
		t.Fatal(jobs)
	}
	if err := store.FinishRender(t.Context(), *a, "key", "v1", 10); err != nil {
		t.Fatal(err)
	}
	events := e.call("GET", e.renders+"/events", nil, e.member, 200)
	if !bytes.Contains(events.Body.Bytes(), []byte(j.ID)) || !bytes.Contains(events.Body.Bytes(), []byte("ready")) {
		t.Fatal("reconnected event did not contain durable state")
	}
}
