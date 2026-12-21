package application

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

// EpisodeStore verifies live permissions and serializes changes to each work.
type EpisodeStore interface {
	ListWorks(context.Context, domain.WorkspaceActor, string) ([]domain.WorkSummary, error)
	CreateEpisode(context.Context, domain.WorkspaceActor, string, string, string) (domain.Work, error)
	ReadWork(context.Context, domain.WorkspaceActor, string, string) (domain.WorkDetail, error)
	SaveScript(context.Context, domain.WorkspaceActor, string, string, []domain.Scene) (domain.ScriptVersion, error)
	SaveStoryboard(context.Context, domain.WorkspaceActor, string, string, string, []domain.ShotPlan) (domain.StoryboardVersion, error)
	ListCandidates(context.Context, domain.WorkspaceActor, string, string) ([]domain.ShotCandidate, error)
	AddCandidate(context.Context, domain.WorkspaceActor, string, string, int, string, string) (domain.ShotCandidate, error)
	SaveShot(context.Context, domain.WorkspaceActor, string, string, ShotSelection) (domain.StoryboardVersion, error)
}
type ShotSelection struct {
	ExpectedRevision  int    `json:"expectedRevision" binding:"required"`
	VisualCandidateID string `json:"visualCandidateId"`
	AudioCandidateID  string `json:"audioCandidateId"`
	Subtitle          string `json:"subtitle"`
}

// Episodes validates editor input before storing a new revision.
type Episodes struct{ EpisodeStore }

func (e Episodes) CreateEpisode(ctx context.Context, actor domain.WorkspaceActor, ipID, title, brief string) (domain.Work, error) {
	title = strings.TrimSpace(title)
	if !validAssetText(title, 120) || !workText(brief, 4000) {
		return domain.Work{}, domain.ErrWorkInput
	}
	return e.EpisodeStore.CreateEpisode(ctx, actor, ipID, title, strings.TrimSpace(brief))
}

var productionID = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

func workText(s string, max int) bool {
	return utf8.RuneCountInString(s) <= max && !strings.ContainsRune(s, '\x00')
}
func (e Episodes) SaveScript(ctx context.Context, actor domain.WorkspaceActor, workID, expected string, scenes []domain.Scene) (domain.ScriptVersion, error) {
	if len(scenes) == 0 || len(scenes) > 200 {
		return domain.ScriptVersion{}, domain.ErrWorkInput
	}
	seen := map[string]bool{}
	for _, s := range scenes {
		if !productionID.MatchString(s.ID) || seen[s.ID] || !validAssetText(strings.TrimSpace(s.Title), 160) || !workText(s.Action, 8000) || !workText(s.Dialogue, 8000) {
			return domain.ScriptVersion{}, domain.ErrWorkInput
		}
		seen[s.ID] = true
	}
	return e.EpisodeStore.SaveScript(ctx, actor, workID, expected, scenes)
}
func (e Episodes) SaveStoryboard(ctx context.Context, actor domain.WorkspaceActor, workID, expected, script string, shots []domain.ShotPlan) (domain.StoryboardVersion, error) {
	if len(shots) == 0 || len(shots) > 300 {
		return domain.StoryboardVersion{}, domain.ErrWorkInput
	}
	seen := map[string]bool{}
	for _, s := range shots {
		if !productionID.MatchString(s.ID) || seen[s.ID] || s.DurationMS <= 0 || s.DurationMS > 600000 || !validAssetText(strings.TrimSpace(s.Picture), 4000) || !workText(s.Framing, 320) || !workText(s.Characters, 1000) || !workText(s.Sound, 2000) || (s.CanonID == "") != (s.CanonVersionID == "") {
			return domain.StoryboardVersion{}, domain.ErrWorkInput
		}
		seen[s.ID] = true
	}
	return e.EpisodeStore.SaveStoryboard(ctx, actor, workID, expected, script, shots)
}
func (e Episodes) SaveShot(ctx context.Context, actor domain.WorkspaceActor, workID, shotID string, input ShotSelection) (domain.StoryboardVersion, error) {
	if input.ExpectedRevision < 1 || !workText(input.Subtitle, 4000) {
		return domain.StoryboardVersion{}, domain.ErrWorkInput
	}
	return e.EpisodeStore.SaveShot(ctx, actor, workID, shotID, input)
}
