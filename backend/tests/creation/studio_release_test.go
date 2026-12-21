package creation_test

import (
	"bytes"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/http/studio"
	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/postgres"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

func publicationRequest(expected string, copy domain.ReleaseCopy) studio.PublishRequest {
	return studio.PublishRequest{ReleaseCopy: copy, ExpectedReleaseID: &expected}
}
func reviewedFilm(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/reviewed.mp4")
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func finishForPublication(t *testing.T, e *reviewedEpisode, film []byte) string {
	t.Helper()
	j := e.freeze()
	store := postgres.NewStore(e.pool)
	a, err := store.ClaimRender(t.Context())
	if err != nil || a == nil {
		t.Fatalf("claim review: %v", err)
	}
	e.bucket.put("published-preview", "immutable", "video/mp4", film)
	if err := store.FinishRender(t.Context(), *a, "published-preview", "immutable", int64(len(film))); err != nil {
		t.Fatal(err)
	}
	return j.ID
}
func TestPublishPrerequisites(t *testing.T) {
	e := preparedEpisode(t)
	publication := e.base() + "/works/" + e.work.ID + "/publication"
	copy := domain.ReleaseCopy{Intro: "访客介绍", Breakdown: "制作拆解"}
	request := publicationRequest("", copy)
	e.call("GET", publication, nil, e.member, 403)
	e.call("GET", publication, nil, nil, 401)
	e.call("POST", e.renders+"/unreviewed/publication", request, e.owner, 409)
	film := reviewedFilm(t)
	renderID := finishForPublication(t, e, film)
	url := e.renders + "/" + renderID
	if got := e.call("POST", url+"/publication", request, e.owner, 409); !strings.Contains(got.Body.String(), "publication_rights_missing") {
		t.Fatal(got.Body.String())
	}
	e.openPublic()
	e.call("POST", url+"/publication-preview", copy, e.member, 403)
	projected := productionResponse[domain.Release](t, e.call("POST", url+"/publication-preview", copy, e.owner, 200))
	if projected.Intro != copy.Intro || len(projected.Transcript) != 2 || len(projected.Credits) != 1 || projected.MediaURL != url+"/media" {
		t.Fatalf("bad preview %+v", projected)
	}
	e.call("GET", "/api/works/"+e.work.ID, nil, nil, 404)
	e.bucket.put("published-preview", "immutable", "video/mp4", bytes.Repeat([]byte("x"), len(film)))
	e.call("POST", url+"/publication", request, e.owner, 503)
	e.bucket.put("published-preview", "immutable", "video/mp4", film)
	e.call("POST", url+"/publication", request, e.member, 403)
	e.call("POST", url+"/publication", request, e.owner, 201)
}
func TestReleaseAtomicSwitch(t *testing.T) {
	e := preparedEpisode(t)
	id := finishForPublication(t, e, reviewedFilm(t))
	e.openPublic()
	url := e.renders + "/" + id + "/publication"
	status := e.base() + "/works/" + e.work.ID + "/publication"
	public := "/api/works/" + e.work.ID
	second := e.call("POST", "/api/identity/sessions", map[string]string{"email": "owner-" + e.workspace + "@example.test", "password": "Upload-integration-123"}, nil, 200).Result().Cookies()[0]
	state := func(session *http.Cookie) domain.PublicationState {
		return productionResponse[domain.PublicationState](t, e.call("GET", status, nil, session, 200))
	}
	before := state(e.owner)
	other := state(second)
	if before.HeadID != "" || other.Status != "unpublished" {
		t.Fatal(before, other)
	}
	first := publicationRequest(before.HeadID, domain.ReleaseCopy{Intro: "第一版", Breakdown: "第一份拆解"})
	v1 := productionResponse[studio.PublishedVersion](t, e.call("POST", url, first, e.owner, 201)).Version
	again := productionResponse[studio.PublishedVersion](t, e.call("POST", url, first, e.owner, 201)).Version
	if again != v1 || len(state(second).History) != 1 {
		t.Fatal("retry produced another release")
	}
	stale := publicationRequest(other.HeadID, domain.ReleaseCopy{Intro: "另一页", Breakdown: "旧编辑"})
	e.call("POST", url, stale, second, 409)
	update := publicationRequest(v1, domain.ReleaseCopy{Intro: "第二版", Breakdown: "第二份拆解"})
	// Interrupt the audit write after the old pointer has been switched within the same transaction.
	name := pgx.Identifier{"fail_release_" + strings.ReplaceAll(e.work.ID, "-", "")}.Sanitize()
	e.exec("CREATE FUNCTION " + name + "() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''injected release failure''; END'")
	defer e.exec("DROP FUNCTION " + name + "() CASCADE")
	e.exec("CREATE TRIGGER " + name + " BEFORE INSERT ON studio_release_events FOR EACH ROW WHEN (NEW.work_id='" + e.work.ID + "') EXECUTE FUNCTION " + name + "()")
	e.call("POST", url, update, second, 503)
	e.exec("DROP TRIGGER " + name + " ON studio_release_events")
	if old := productionResponse[domain.Release](t, e.call("GET", public, nil, nil, 200)); old.Version != v1 || old.Intro != "第一版" {
		t.Fatal(old)
	}
	v2 := productionResponse[studio.PublishedVersion](t, e.call("POST", url, update, second, 201)).Version
	e.call("DELETE", status, studio.WithdrawRequest{ExpectedReleaseID: v1, Reason: "过期操作"}, e.owner, 409)
	if current := productionResponse[domain.Release](t, e.call("GET", public, nil, nil, 200)); current.Version != v2 || current.Breakdown != "第二份拆解" {
		t.Fatal(current)
	}
	withdrawal := studio.WithdrawRequest{ExpectedReleaseID: v2, Reason: "更换授权"}
	e.call("DELETE", status, withdrawal, second, 204)
	e.call("DELETE", status, withdrawal, second, 204)
	closed := state(e.owner)
	if closed.Status != "withdrawn" || closed.HeadID == v2 || closed.ReleaseID != v2 || len(closed.History) != 3 || closed.History[0].Reason != "更换授权" || closed.History[0].ActorID == "" {
		t.Fatal(closed)
	}
	e.call("GET", public, nil, nil, 404)
	e.call("GET", public+"/versions/"+v2+"/media", nil, nil, 404)
	e.call("POST", url, publicationRequest(v2, first.ReleaseCopy), e.owner, 409)
	e.call("POST", url, publicationRequest(closed.HeadID, first.ReleaseCopy), e.owner, 201)
	if current := state(second); len(current.History) != 4 || current.Status != "published" || current.HeadID == v2 || current.History[1].Reason != "更换授权" {
		t.Fatal(current)
	}
}
