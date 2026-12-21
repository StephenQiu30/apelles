package creation_test

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/http/studio"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

func productionResponse[T any](t *testing.T, res *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

type episodeFixture struct {
	*assetFixture
	work   domain.Work
	script domain.ScriptVersion
	path   string
}

func newEpisodeFixture(t *testing.T) *episodeFixture {
	return newIPEpisode(t, newAssetFixture(t), "潮汐")
}
func newIPEpisode(t *testing.T, f *assetFixture, title string) *episodeFixture {
	t.Helper()
	w := productionResponse[domain.Work](t, f.call("POST", f.base()+"/works", studio.CreateEpisodeRequest{Title: title, Brief: "动态漫"}, f.owner, 201))
	e := &episodeFixture{assetFixture: f, work: w, path: "/api/studio/workspaces/" + f.workspace + "/works/" + w.ID}
	e.script = e.saveScript("", []domain.Scene{{ID: "arrival", Title: "海边", Action: "推门", Dialogue: "回来啦"}, {ID: "harbor", Title: "港口", Action: "船驶出", Dialogue: "再见"}})
	return e
}
func (e *episodeFixture) saveScript(expected string, scenes []domain.Scene) domain.ScriptVersion {
	e.t.Helper()
	return productionResponse[domain.ScriptVersion](e.t, e.call("POST", e.path+"/scripts", studio.SaveScriptRequest{ExpectedVersionID: expected, Scenes: scenes}, e.member, 201))
}
func (e *episodeFixture) read() domain.WorkDetail {
	return productionResponse[domain.WorkDetail](e.t, e.call("GET", e.path, nil, e.member, 200))
}
func (e *episodeFixture) saveBoard(expected, scriptID string, shots []domain.ShotPlan) domain.StoryboardVersion {
	return productionResponse[domain.StoryboardVersion](e.t, e.call("POST", e.path+"/storyboards", studio.SaveStoryboardRequest{ExpectedVersionID: expected, ScriptVersionID: scriptID, Shots: shots}, e.member, 201))
}
func pilotPlans() []domain.ShotPlan {
	return []domain.ShotPlan{{ID: "door", SceneID: "arrival", Picture: "门被推开", DurationMS: 12000}, {ID: "boat", SceneID: "harbor", Picture: "船离开码头", DurationMS: 18000}}
}

func TestScriptRecovery(t *testing.T) {
	e := newEpisodeFixture(t)
	// An independent authorized editor saves changes while the first tab is offline.
	first := e.read()
	if len(first.Scripts) != 1 || len(first.Scripts[0].Scenes) != 2 || first.Board != nil {
		t.Fatalf("unexpected new work: %+v", first)
	}
	scenes := append([]domain.Scene(nil), e.script.Scenes...)
	scenes[0].Dialogue = "我回来了"
	updated := productionResponse[domain.ScriptVersion](t, e.call("POST", e.path+"/scripts", studio.SaveScriptRequest{ExpectedVersionID: e.script.ID, Scenes: scenes}, e.owner, 201))
	e.call("POST", e.path+"/scripts", studio.SaveScriptRequest{ExpectedVersionID: e.script.ID, Scenes: first.Scripts[0].Scenes}, e.member, 409)
	reloaded := e.read()
	if reloaded.Work.CurrentScriptID != updated.ID || !reflect.DeepEqual(reloaded.Scripts[0].Scenes, scenes) || !reflect.DeepEqual(reloaded.Scripts[1], e.script) {
		t.Fatalf("snapshot lost: %+v", reloaded)
	}
	e.call("GET", e.path, nil, e.other, 403)
	e.call("DELETE", e.base()+"/members/"+e.memberID, nil, e.owner, 204)
	e.call("POST", e.path+"/scripts", studio.SaveScriptRequest{ExpectedVersionID: updated.ID, Scenes: scenes}, e.member, 403)
	e.call("GET", e.path, nil, e.member, 403)
}

func TestStoryboardOrder(t *testing.T) {
	e := newEpisodeFixture(t)
	canon := productionResponse[domain.Canon](t, e.call("POST", e.base()+"/canons", map[string]string{"kind": "character", "title": "海鸥", "content": "白色羽毛"}, e.owner, 201))
	canonPath := e.base() + "/canons/" + canon.ID + "/versions"
	v1 := canon.Versions[0].ID
	e.call("POST", canonPath+"/"+v1+"/approval", map[string]string{"expectedCurrentId": ""}, e.owner, 200)
	plans := pilotPlans()
	plans[0].CanonID = canon.ID
	plans[0].CanonVersionID = v1
	first := e.saveBoard("", e.script.ID, plans)
	list := productionResponse[studio.WorkList](t, e.call("GET", e.base()+"/works", nil, e.member, 200))
	if len(list.Items) != 1 || list.Items[0].PendingShots != 2 || list.Items[0].ID != e.work.ID {
		t.Fatalf("invalid production list: %+v", list)
	}
	v2 := productionResponse[domain.CanonVersion](t, e.call("POST", canonPath, map[string]string{"content": "灰翼"}, e.member, 201))
	e.call("POST", canonPath+"/"+v2.ID+"/approval", map[string]string{"expectedCurrentId": v1}, e.owner, 200)
	plans[0], plans[1] = plans[1], plans[0]
	plans[0].DurationMS = 16000
	second := e.saveBoard(first.ID, e.script.ID, plans)
	if second.Shots[1].CanonVersionID != v1 || second.Shots[0].SceneID != "harbor" || second.Shots[0].DurationMS != 16000 || second.ScriptVersionID != e.script.ID {
		t.Fatalf("reorder lost version or source: %+v", second)
	}
	old := productionResponse[domain.WorkDetail](t, e.call("GET", e.path+"?boardVersionId="+first.ID, nil, e.member, 200))
	if !reflect.DeepEqual(old.Board, &first) {
		t.Fatalf("historical storyboard changed: %+v", old)
	}
	plans[0].SceneID = "foreign"
	e.call("POST", e.path+"/storyboards", studio.SaveStoryboardRequest{ExpectedVersionID: second.ID, ScriptVersionID: e.script.ID, Shots: plans}, e.member, 400)
	plans[0].SceneID = "harbor"
	plans[1].CanonVersionID = "foreign"
	e.call("POST", e.path+"/storyboards", studio.SaveStoryboardRequest{ExpectedVersionID: second.ID, ScriptVersionID: e.script.ID, Shots: plans}, e.member, 400)
}
