package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

func findShot(board *domain.StoryboardVersion, shotID string) (*domain.Shot, error) {
	for i := range board.Shots {
		if board.Shots[i].ID == shotID {
			return &board.Shots[i], nil
		}
	}
	return nil, domain.ErrWorkNotFound
}

// Lock the permission used to select media until the new shot revision commits.
func checkShotAsset(ctx context.Context, tx pgx.Tx, actor domain.WorkspaceActor, w domain.Work, id, slot string) (string, string, error) {
	var mime, title, source string
	err := tx.QueryRow(ctx, `SELECT v.content_type,v.title,CASE WHEN 'browse'=ANY(p.allowed_purposes) THEN v.source ELSE '' END FROM studio_asset_versions v
 JOIN studio_asset_policies p ON (v.workspace_id,v.ip_id,v.id)=(p.workspace_id,p.ip_id,p.asset_version_id)
 WHERE v.workspace_id=$1 AND v.ip_id=$2 AND v.id=$3 AND 'production'=ANY(p.allowed_purposes) FOR SHARE OF p`, actor.WorkspaceID, w.IPID, id).Scan(&mime, &title, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", domain.ErrMembershipNotFound
	}
	if err != nil {
		return "", "", err
	}
	if !(slot == "visual" && strings.HasPrefix(mime, "image/") || slot == "audio" && strings.HasPrefix(mime, "audio/")) {
		return "", "", domain.ErrWorkInput
	}
	return title, source, nil
}
func (s *Store) AddCandidate(ctx context.Context, actor domain.WorkspaceActor, workID, shotID string, revision int, slot, assetID string) (domain.ShotCandidate, error) {
	c := domain.ShotCandidate{ShotID: shotID, Revision: revision, Slot: slot, AssetVersionID: assetID}
	err := s.withWork(ctx, actor, workID, func(tx pgx.Tx, w domain.Work) error {
		b, err := storyVersion(ctx, tx, w.ID, w.CurrentBoardID)
		if err != nil {
			return err
		}
		shot, err := findShot(&b, shotID)
		if err != nil {
			return err
		}
		if revision != shot.Revision {
			// A result may finish after the editor changes the shot. Archive it
			// against its original input only; adoption still requires a current revision.
			var existed bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM studio_storyboard_versions
 WHERE work_id=$1 AND shots @> jsonb_build_array(jsonb_build_object('id',$2::text,'revision',$3::int)))`, w.ID, shot.ID, revision).Scan(&existed); err != nil {
				return err
			}
			if !existed {
				return domain.ErrWorkConflict
			}
		}
		c.Title, c.Source, err = checkShotAsset(ctx, tx, actor, w, assetID, slot)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO studio_shot_candidates(work_id,shot_id,revision,slot,asset_version_id) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(work_id,shot_id,revision,slot,asset_version_id) DO UPDATE SET slot=excluded.slot RETURNING id`, w.ID, shotID, revision, slot, assetID).Scan(&c.ID)
	})
	return c, err
}
func (s *Store) ListCandidates(ctx context.Context, actor domain.WorkspaceActor, workID, shotID string) ([]domain.ShotCandidate, error) {
	var items []domain.ShotCandidate
	err := s.withWork(ctx, actor, workID, func(tx pgx.Tx, w domain.Work) error {
		board, err := storyVersion(ctx, tx, w.ID, w.CurrentBoardID)
		if err != nil {
			return err
		}
		if _, err := findShot(&board, shotID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT c.id,c.shot_id,c.revision,c.slot,c.asset_version_id,v.title,CASE WHEN 'browse'=ANY(p.allowed_purposes) THEN v.source ELSE '' END FROM studio_shot_candidates c
 JOIN studio_asset_versions v ON v.workspace_id=$1 AND v.ip_id=$2 AND v.id=c.asset_version_id
 JOIN studio_asset_policies p ON (v.workspace_id,v.ip_id,v.id)=(p.workspace_id,p.ip_id,p.asset_version_id)
 WHERE c.work_id=$3 AND c.shot_id=$4 AND p.allowed_purposes && ARRAY['production','browse'] ORDER BY c.created_at DESC,c.id`, actor.WorkspaceID, w.IPID, w.ID, shotID)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[domain.ShotCandidate])
		return err
	})
	return items, err
}
func selectedAsset(ctx context.Context, tx pgx.Tx, actor domain.WorkspaceActor, w domain.Work, shot *domain.Shot, slot, candidate, current string) (string, error) {
	if candidate != "" {
		var revision int
		err := tx.QueryRow(ctx, `SELECT asset_version_id,revision FROM studio_shot_candidates WHERE work_id=$1 AND shot_id=$2 AND slot=$3 AND id=$4`, w.ID, shot.ID, slot, candidate).Scan(&current, &revision)
		if err != nil {
			return "", workError(err)
		}
		if revision != shot.Revision {
			return "", domain.ErrWorkConflict
		}
	}
	if current != "" {
		_, _, err := checkShotAsset(ctx, tx, actor, w, current, slot)
		return current, err
	}
	return "", nil
}
func (s *Store) SaveShot(ctx context.Context, actor domain.WorkspaceActor, workID, shotID string, input application.ShotSelection) (domain.StoryboardVersion, error) {
	var b domain.StoryboardVersion
	err := s.withWork(ctx, actor, workID, func(tx pgx.Tx, w domain.Work) error {
		var err error
		b, err = storyVersion(ctx, tx, w.ID, w.CurrentBoardID)
		if err != nil {
			return err
		}
		shot, err := findShot(&b, shotID)
		if err != nil {
			return err
		}
		if shot.Revision != input.ExpectedRevision || slices.Contains(shot.ReviewFields, "source") {
			return domain.ErrWorkConflict
		}
		shot.VisualAssetID, err = selectedAsset(ctx, tx, actor, w, shot, "visual", input.VisualCandidateID, shot.VisualAssetID)
		if err != nil {
			return err
		}
		shot.AudioAssetID, err = selectedAsset(ctx, tx, actor, w, shot, "audio", input.AudioCandidateID, shot.AudioAssetID)
		if err != nil {
			return err
		}
		shot.Subtitle = input.Subtitle
		shot.ReviewFields = slices.DeleteFunc(shot.ReviewFields, func(field string) bool {
			switch field {
			case "visual":
				return shot.VisualAssetID != ""
			case "audio":
				return shot.AudioAssetID != ""
			case "subtitle":
				return strings.TrimSpace(shot.Subtitle) != ""
			}
			return false
		})
		shot.Revision = b.Number + 1
		return appendBoard(ctx, tx, w, actor, &b)
	})
	return b, err
}
