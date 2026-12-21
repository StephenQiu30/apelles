package creation_test

import (
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/http/studio"
	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/postgres"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

func TestRemixReviewCycle(t *testing.T) {
	e := preparedEpisode(t)
	j := e.freeze()
	store := postgres.NewStore(e.pool)
	a, err := store.ClaimRender(t.Context())
	if err != nil || a == nil {
		t.Fatal(err)
	}
	film := reviewedFilm(t)
	e.bucket.put("output", "v", "video/mp4", film)
	if err = store.FinishRender(t.Context(), *a, "output", "v", int64(len(film))); err != nil {
		t.Fatal(err)
	}
	e.openPublic()
	asset := e.assets[0]
	policy := e.base() + "/assets/" + asset + "/policy"
	e.call("PUT", policy, map[string]any{"purpose": "remix", "decision": "open", "expectedRevision": 2}, e.owner, 200)
	version := productionResponse[studio.PublishedVersion](t, e.call("POST", e.renders+"/"+j.ID+"/publication", publicationRequest("", domain.ReleaseCopy{Intro: "成片", Breakdown: "分场", RemixRules: "创作一页分镜并署名"}), e.owner, 201))
	api := "/api/works/" + e.work.ID + "/remix"
	b := productionResponse[domain.RemixBrief](t, e.call("GET", api+"/brief", nil, nil, 200))
	if len(b.Assets) != 1 || b.Assets[0].ID != asset || b.Rules == "" {
		t.Fatal(b)
	}
	e.call("GET", b.Assets[0].ContentURL, nil, nil, 401)
	e.call("GET", b.Assets[0].ContentURL, nil, e.other, 200)
	draft := studio.RemixDraftRequest{Title: "潮汐的另一面", Body: "初稿画面", Credit: "试点作者", AssetID: asset, ReleaseID: version.Version}
	e.call("PUT", api+"/draft", draft, nil, 401)
	e.call("PUT", api+"/draft", draft, e.other, 200)
	private := productionResponse[domain.RemixDesk](t, e.call("GET", api+"/draft", nil, e.member, 200))
	if private.Draft != nil || len(private.Submissions) != 0 {
		t.Fatal("foreign draft visible")
	}
	e.call("POST", api+"/submissions", studio.SubmitDraftRequest{Revision: 1}, e.other, 204)
	queue := e.base() + "/works/" + e.work.ID + "/remix-submissions"
	e.call("GET", queue, nil, e.member, 403)
	list := productionResponse[[]domain.RemixSubmission](t, e.call("GET", queue, nil, e.owner, 200))
	if len(list) != 1 || list[0].Body != draft.Body {
		t.Fatal(list)
	}
	review := func(id, status, reason string, code int) {
		e.call("POST", queue+"/"+id+"/review", studio.ReviewRemixRequest{Status: status, Feedback: reason}, e.owner, code)
	}
	review(list[0].ID, "returned", "补充海岸远景", 204)
	draft.Body = "修订后的远景"
	draft.Revision = 1
	e.call("PUT", api+"/draft", draft, e.other, 200)
	e.call("POST", api+"/submissions", studio.SubmitDraftRequest{Revision: 2}, e.other, 204)
	list = productionResponse[[]domain.RemixSubmission](t, e.call("GET", queue, nil, e.owner, 200))
	if len(list) != 2 || list[1].Revision != 1 || list[1].Body != "初稿画面" || list[1].Feedback != "补充海岸远景" {
		t.Fatalf("prior snapshot changed: %v", list)
	}
	review(list[0].ID, "approved", "", 204)
	review(list[0].ID, "published", "", 204)
	open := productionResponse[[]domain.PublicRemix](t, e.call("GET", api+"/entries", nil, nil, 200))
	if len(open) != 1 || open[0].Body != draft.Body || open[0].Credit != draft.Credit || open[0].SourceReleaseID != version.Version {
		t.Fatal(open)
	}
	e.call("PUT", policy, map[string]any{"purpose": "remix", "decision": "withdraw", "expectedRevision": 3}, e.owner, 200)
	e.call("GET", b.Assets[0].ContentURL, nil, e.other, 409)
	e.call("POST", api+"/submissions", studio.SubmitDraftRequest{Revision: 2}, e.other, 409)
	if opened := productionResponse[[]domain.PublicRemix](t, e.call("GET", api+"/entries", nil, nil, 200)); len(opened) != 0 {
		t.Fatal(opened)
	}
	retained := productionResponse[domain.RemixDesk](t, e.call("GET", api+"/draft", nil, e.other, 200))
	if retained.Draft.Body != draft.Body || !retained.Submissions[0].NeedsReview {
		t.Fatal(retained)
	}
	e.call("PUT", policy, map[string]any{"purpose": "remix", "decision": "open", "expectedRevision": 4}, e.owner, 200)
	if opened := productionResponse[[]domain.PublicRemix](t, e.call("GET", api+"/entries", nil, nil, 200)); len(opened) != 0 {
		t.Fatal("regrant republished draft")
	}
	review(list[0].ID, "returned", "重新取得素材许可", 204)
}
