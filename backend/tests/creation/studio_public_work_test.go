package creation_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/http/studio"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

func TestPublicProjection(t *testing.T) {
	e := preparedEpisode(t)
	id := finishForPublication(t, e, reviewedFilm(t))
	e.openPublic()
	privateText := "工作室私密角色草案"
	e.call("POST", e.base()+"/canons", map[string]string{"kind": "character", "title": privateText, "content": privateText}, e.owner, 201)
	e.exec("UPDATE studio_ips SET title=$3 WHERE workspace_id=$1 AND id=$2", e.workspace, e.ip, privateText)
	var publicID string
	if err := e.pool.QueryRow(t.Context(), "SELECT public_id FROM studio_ips WHERE workspace_id=$1 AND id=$2", e.workspace, e.ip).Scan(&publicID); err != nil {
		t.Fatal(err)
	}
	ipURL := "/api/ips/" + publicID
	e.call("GET", ipURL, nil, nil, 404)
	e.call("GET", "/api/ips/"+e.ip, nil, nil, 404)
	film := e.renders + "/" + id + "/publication"
	copy := domain.ReleaseCopy{Intro: "港口试映", Breakdown: "公开拆解"}
	publish := func(expected string) string {
		return productionResponse[studio.PublishedVersion](t, e.call("POST", film, publicationRequest(expected, copy), e.owner, 201)).Version
	}
	v1 := publish("")
	response := e.call("GET", ipURL, nil, nil, 200)
	empty := productionResponse[domain.PublicIP](t, response)
	if empty.Name != "" || len(empty.Works) != 1 || empty.Works[0].WorkID != e.work.ID || strings.Contains(response.Body.String(), "characters") || strings.Contains(response.Body.String(), "world") {
		t.Fatal(response.Body.String())
	}
	copy.PublicIPCopy = domain.PublicIPCopy{IPName: "港口来信", Characters: "守灯人阿夏", World: "冬夜的港口"}
	v2 := publish(v1)
	other := preparedEpisode(t)
	otherID := finishForPublication(t, other, reviewedFilm(t))
	other.openPublic()
	otherCopy := domain.ReleaseCopy{Intro: "另一 IP 的介绍", Breakdown: "另一 IP 的拆解", PublicIPCopy: domain.PublicIPCopy{Characters: "另一 IP 的角色"}}
	other.call("POST", other.renders+"/"+otherID+"/publication", publicationRequest("", otherCopy), other.owner, 201)
	// Two tenants can independently use the same internal project ID.
	e.exec("INSERT INTO studio_ips(workspace_id,id,owner_id,title) SELECT workspace_id,$2,user_id,$3 FROM workspace_members WHERE workspace_id=$1 AND role='owner'", e.otherWorkspace, e.ip, privateText)
	t.Cleanup(func() { e.exec("DELETE FROM studio_ips WHERE workspace_id=$1 AND id=$2", e.otherWorkspace, e.ip) })
	response = e.call("GET", ipURL, nil, nil, 200)
	page := productionResponse[domain.PublicIP](t, response)
	if response.Header().Get("Cache-Control") != "no-store" || page.Name != copy.IPName || len(page.Works) != 1 || page.Works[0].PublicIPCopy != copy.PublicIPCopy {
		t.Fatal(response.Body.String())
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &fields); err != nil || len(fields) != 2 {
		t.Fatal(response.Body.String())
	}
	var works []map[string]json.RawMessage
	if err := json.Unmarshal(fields["works"], &works); err != nil || len(works) != 1 || len(works[0]) != 6 {
		t.Fatal(response.Body.String())
	}
	for _, path := range []string{ipURL, "/api/works/" + e.work.ID, "/api/works"} {
		res := e.call("GET", path, nil, nil, 200)
		for _, secret := range []string{privateText, e.workspace, e.ip, "published-preview", "objectKey", "reviewerId", "publisherId", "actorId", "withdrawalCursor"} {
			if strings.Contains(res.Body.String(), secret) {
				t.Fatalf("%s exposed %q", path, secret)
			}
		}
		if path != "/api/works" && strings.Contains(res.Body.String(), otherCopy.Characters) {
			t.Fatal(res.Body.String())
		}
	}
	current := productionResponse[domain.Release](t, e.call("GET", "/api/works/"+e.work.ID, nil, nil, 200))
	distinct := productionResponse[domain.Release](t, e.call("GET", "/api/works/"+other.work.ID, nil, nil, 200))
	if current.PublicIPID != publicID || current.PublicIPID == distinct.PublicIPID {
		t.Fatal(current, distinct)
	}
	sibling := prepareIPEpisode(newIPEpisode(t, e.assetFixture, "灯塔续集"))
	siblingID := finishForPublication(t, sibling, reviewedFilm(t))
	sibling.openPublic()
	siblingCopy := domain.ReleaseCopy{Intro: "续集介绍", Breakdown: "续集拆解"}
	siblingVersion := productionResponse[studio.PublishedVersion](t, sibling.call("POST", sibling.renders+"/"+siblingID+"/publication", publicationRequest("", siblingCopy), sibling.owner, 201)).Version
	collection := productionResponse[domain.PublicIP](t, e.call("GET", ipURL, nil, nil, 200))
	if len(collection.Works) != 2 || collection.Works[0].WorkID != sibling.work.ID || collection.Works[1].WorkID != e.work.ID {
		t.Fatal(collection)
	}
	e.call("DELETE", e.base()+"/works/"+e.work.ID+"/publication", studio.WithdrawRequest{ExpectedReleaseID: v2, Reason: "试映结束"}, e.owner, 204)
	surviving := productionResponse[domain.PublicIP](t, e.call("GET", ipURL, nil, nil, 200))
	if len(surviving.Works) != 1 || surviving.Works[0].WorkID != sibling.work.ID || surviving.Name != "" || surviving.Works[0].Characters != "" {
		t.Fatal(surviving)
	}
	sibling.call("DELETE", sibling.base()+"/works/"+sibling.work.ID+"/publication", studio.WithdrawRequest{ExpectedReleaseID: siblingVersion, Reason: "试映结束"}, sibling.owner, 204)
	e.call("GET", ipURL, nil, nil, 404)
	e.call("GET", current.MediaURL, nil, nil, 404)
	secondPage := productionResponse[domain.PublicIP](t, e.call("GET", "/api/ips/"+distinct.PublicIPID, nil, nil, 200))
	if len(secondPage.Works) != 1 || secondPage.Works[0].WorkID != other.work.ID {
		t.Fatal(secondPage)
	}
}
