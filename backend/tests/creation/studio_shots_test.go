package creation_test

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/http/studio"
	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

// A real PCM header and a short silent sample exercise media signature checks.
func pilotWAV() []byte {
	data := make([]byte, 44+1600)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], 8000)
	binary.LittleEndian.PutUint32(data[28:], 16000)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(len(data)-44))
	return data
}
func (e *episodeFixture) registerMedia(name, mime string, data []byte) string {
	e.t.Helper()
	digest := sha256.Sum256(data)
	e.file = domain.AssetFile{Title: name, ContentType: mime, Size: int64(len(data)), SHA256: hex.EncodeToString(digest[:])}
	ticket, key := e.begin()
	e.bucket.put(key, "immutable", mime, data)
	return productionResponse[domain.AssetVersion](e.t, e.call("POST", e.base()+"/asset-uploads/"+ticket.UploadID+"/register", e.rights, e.member, 201)).ID
}
func (e *episodeFixture) candidate(shot domain.Shot, slot, id string) domain.ShotCandidate {
	return productionResponse[domain.ShotCandidate](e.t, e.call("POST", e.path+"/shots/"+shot.ID+"/candidates", studio.AddCandidateRequest{ExpectedRevision: shot.Revision, Slot: slot, AssetVersionID: id}, e.member, 201))
}
func (e *episodeFixture) adopt(shot domain.Shot, visual, audio, subtitle string) domain.StoryboardVersion {
	return productionResponse[domain.StoryboardVersion](e.t, e.call("POST", e.path+"/shots/"+shot.ID+"/revisions", application.ShotSelection{ExpectedRevision: shot.Revision, VisualCandidateID: visual, AudioCandidateID: audio, Subtitle: subtitle}, e.member, 201))
}
func TestShotRevision(t *testing.T) {
	e := newEpisodeFixture(t)
	b := e.saveBoard("", e.script.ID, pilotPlans())
	picture := e.registerMedia("海边.png", "image/png", e.data)
	audio := e.registerMedia("对白.wav", "audio/wav", pilotWAV())
	for i := range b.Shots {
		shot := b.Shots[i]
		visual := e.candidate(shot, "visual", picture)
		voice := e.candidate(shot, "audio", audio)
		b = e.adopt(shot, visual.ID, voice.ID, e.script.Scenes[i].Dialogue)
	}
	scenes := slices.Clone(e.script.Scenes)
	scenes[0].Dialogue = "风停了"
	e.saveScript(e.script.ID, scenes)
	updated := e.read().Board
	if !slices.Equal(updated.Shots[0].ReviewFields, []string{"audio", "subtitle"}) || updated.Shots[1].Revision != b.Shots[1].Revision || len(updated.Shots[1].ReviewFields) > 0 {
		t.Fatalf("wrong dependency set: %+v", updated)
	}
	repaired := e.adopt(updated.Shots[0], "", "", scenes[0].Dialogue)
	if len(repaired.Shots[0].ReviewFields) != 0 || repaired.Shots[0].VisualAssetID != picture || repaired.Shots[0].AudioAssetID != audio || repaired.Shots[1].Revision != b.Shots[1].Revision {
		t.Fatalf("wrong local repair: %+v", repaired)
	}
}
func TestCandidateAdoption(t *testing.T) {
	e := newEpisodeFixture(t)
	b := e.saveBoard("", e.script.ID, pilotPlans())
	shot := b.Shots[0]
	picture := e.registerMedia("门.png", "image/png", e.data)
	path := e.path + "/shots/" + shot.ID
	e.call("POST", path+"/candidates", studio.AddCandidateRequest{ExpectedRevision: shot.Revision, Slot: "audio", AssetVersionID: picture}, e.member, 400)
	c := e.candidate(shot, "visual", picture)
	if current := e.read().Board; current.ID != b.ID || current.Shots[0].VisualAssetID != "" {
		t.Fatal("candidate unexpectedly adopted")
	}
	updated := e.adopt(shot, "", "", "旧对白")
	late := e.candidate(shot, "visual", picture)
	if late.ID != c.ID || e.read().Board.ID != updated.ID {
		t.Fatal("late candidate must remain archived against its original inputs")
	}
	e.call("POST", path+"/revisions", application.ShotSelection{ExpectedRevision: updated.Shots[0].Revision, VisualCandidateID: c.ID}, e.member, 409)
	c = e.candidate(updated.Shots[0], "visual", picture)
	e.call("PUT", e.base()+"/assets/"+picture+"/policy", map[string]any{"purpose": "production", "decision": "withdraw", "expectedRevision": 0}, e.owner, 200)
	e.call("POST", path+"/revisions", application.ShotSelection{ExpectedRevision: updated.Shots[0].Revision, VisualCandidateID: c.ID}, e.member, 403)
	if e.read().Board.ID != updated.ID {
		t.Fatal("withdrawn candidate updated storyboard")
	}
}
