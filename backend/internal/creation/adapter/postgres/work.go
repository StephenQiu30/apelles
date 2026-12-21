package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

const workColumns = "id,ip_id,episode_id,title,brief,coalesce(current_script_id,''),coalesce(current_board_id,'')"

func workError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrWorkNotFound
	}
	return err
}
func (s *Store) ListWorks(ctx context.Context, actor domain.WorkspaceActor, ipID string) ([]domain.WorkSummary, error) {
	var works []domain.WorkSummary
	err := s.withIPAccess(ctx, actor, ipID, false, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT w.id,w.ip_id,w.episode_id,w.title,w.brief,coalesce(w.current_script_id,''),coalesce(w.current_board_id,''),
 (SELECT count(*) FROM jsonb_array_elements(b.shots) shot WHERE jsonb_array_length(shot->'reviewFields')>0
 OR coalesce(shot->>'visualAssetId','')='' OR coalesce(shot->>'audioAssetId','')='' OR btrim(coalesce(shot->>'subtitle',''))=''),
 coalesce((SELECT status FROM studio_renders r WHERE r.work_id=w.id ORDER BY r.queued_at DESC,r.id DESC LIMIT 1),'')
 FROM studio_works w LEFT JOIN studio_storyboard_versions b ON (b.work_id,b.id)=(w.id,w.current_board_id)
 WHERE w.workspace_id=$1 AND w.ip_id=$2 ORDER BY w.created_at DESC,w.id`, actor.WorkspaceID, ipID)
		if err != nil {
			return err
		}
		works, err = pgx.CollectRows(rows, pgx.RowToStructByPos[domain.WorkSummary])
		return err
	})
	return works, err
}
func (s *Store) CreateEpisode(ctx context.Context, actor domain.WorkspaceActor, ipID, title, brief string) (domain.Work, error) {
	var w domain.Work
	err := s.withIPAccess(ctx, actor, ipID, false, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "INSERT INTO studio_works(workspace_id,ip_id,title,brief) VALUES($1,$2,$3,$4) RETURNING "+workColumns, actor.WorkspaceID, ipID, title, brief).Scan(&w.ID, &w.IPID, &w.EpisodeID, &w.Title, &w.Brief, &w.CurrentScriptID, &w.CurrentBoardID)
	})
	return w, err
}

// lockWork acquires the project grant before locking the current document heads.
func lockWork(ctx context.Context, tx pgx.Tx, actor domain.WorkspaceActor, id string) (domain.Work, error) {
	var w domain.Work
	var ipID string
	if err := tx.QueryRow(ctx, "SELECT ip_id FROM studio_works WHERE id=$1 AND workspace_id=$2", id, actor.WorkspaceID).Scan(&ipID); err != nil {
		return w, workError(err)
	}
	if _, err := lockIPGrant(ctx, tx, actor, ipID); err != nil {
		return w, err
	}
	err := tx.QueryRow(ctx, "SELECT "+workColumns+" FROM studio_works WHERE id=$1 AND workspace_id=$2 FOR UPDATE", id, actor.WorkspaceID).Scan(&w.ID, &w.IPID, &w.EpisodeID, &w.Title, &w.Brief, &w.CurrentScriptID, &w.CurrentBoardID)
	return w, workError(err)
}
func (s *Store) withWork(ctx context.Context, actor domain.WorkspaceActor, id string, fn func(pgx.Tx, domain.Work) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		w, err := lockWork(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		return fn(tx, w)
	})
}
func storyVersion(ctx context.Context, tx pgx.Tx, workID, id string) (domain.StoryboardVersion, error) {
	var b domain.StoryboardVersion
	err := tx.QueryRow(ctx, "SELECT id,number,script_version_id,shots FROM studio_storyboard_versions WHERE work_id=$1 AND id=$2", workID, id).Scan(&b.ID, &b.Number, &b.ScriptVersionID, &b.Shots)
	return b, workError(err)
}

// LockStoryboard validates the live grant and current pointer for a consuming transaction.
func (s *Store) LockStoryboard(ctx context.Context, tx pgx.Tx, actor domain.WorkspaceActor, workID, boardID string) (domain.Work, domain.StoryboardVersion, error) {
	w, err := lockWork(ctx, tx, actor, workID)
	if err != nil {
		return w, domain.StoryboardVersion{}, err
	}
	if boardID == "" || w.CurrentBoardID != boardID {
		return w, domain.StoryboardVersion{}, domain.ErrWorkConflict
	}
	b, err := storyVersion(ctx, tx, workID, boardID)
	return w, b, err
}
func (s *Store) ReadWork(ctx context.Context, actor domain.WorkspaceActor, workID, boardID string) (domain.WorkDetail, error) {
	var detail domain.WorkDetail
	err := s.withWork(ctx, actor, workID, func(tx pgx.Tx, w domain.Work) error {
		detail.Work = w
		rows, err := tx.Query(ctx, "SELECT id,number,scenes FROM studio_script_versions WHERE work_id=$1 ORDER BY number DESC", w.ID)
		if err != nil {
			return err
		}
		detail.Scripts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[domain.ScriptVersion])
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, "SELECT id,number FROM studio_storyboard_versions WHERE work_id=$1 ORDER BY number DESC", w.ID)
		if err != nil {
			return err
		}
		detail.Boards, err = pgx.CollectRows(rows, pgx.RowToStructByPos[domain.VersionRef])
		if err != nil {
			return err
		}
		if boardID == "" {
			boardID = w.CurrentBoardID
		}
		if boardID != "" {
			b, err := storyVersion(ctx, tx, w.ID, boardID)
			detail.Board = &b
			return err
		}
		return err
	})
	return detail, err
}
func scenesFor(ctx context.Context, tx pgx.Tx, workID, scriptID string) (map[string]domain.Scene, error) {
	var scenes []domain.Scene
	err := tx.QueryRow(ctx, "SELECT scenes FROM studio_script_versions WHERE work_id=$1 AND id=$2", workID, scriptID).Scan(&scenes)
	if err != nil {
		return nil, workError(err)
	}
	return sceneMap(scenes), nil
}
func sceneMap(scenes []domain.Scene) map[string]domain.Scene {
	m := make(map[string]domain.Scene, len(scenes))
	for _, s := range scenes {
		m[s.ID] = s
	}
	return m
}
func appendBoard(ctx context.Context, tx pgx.Tx, w domain.Work, actor domain.WorkspaceActor, board *domain.StoryboardVersion) error {
	board.Number++
	err := tx.QueryRow(ctx, `INSERT INTO studio_storyboard_versions(work_id,number,script_version_id,shots,created_by)
 VALUES($1,$2,$3,$4,$5) RETURNING id`, w.ID, board.Number, board.ScriptVersionID, board.Shots, actor.UserID).Scan(&board.ID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE studio_works SET current_board_id=$2 WHERE id=$1", w.ID, board.ID)
	return err
}
func markShot(shot *domain.Shot, revision int, fields ...string) {
	shot.Revision = revision
	for _, field := range fields {
		if !slices.Contains(shot.ReviewFields, field) {
			shot.ReviewFields = append(shot.ReviewFields, field)
		}
	}
}
func compareScene(shot *domain.Shot, old, next domain.Scene, revision int) {
	if next.ID == "" {
		markShot(shot, revision, "source", "visual", "audio", "subtitle")
		return
	}
	if old.Action != next.Action {
		markShot(shot, revision, "visual")
	}
	if old.Dialogue != next.Dialogue {
		markShot(shot, revision, "audio", "subtitle")
	}
}
func (s *Store) SaveScript(ctx context.Context, actor domain.WorkspaceActor, workID, expected string, scenes []domain.Scene) (domain.ScriptVersion, error) {
	v := domain.ScriptVersion{Scenes: scenes}
	err := s.withWork(ctx, actor, workID, func(tx pgx.Tx, w domain.Work) error {
		if w.CurrentScriptID != expected {
			return domain.ErrWorkConflict
		}
		err := tx.QueryRow(ctx, `INSERT INTO studio_script_versions(work_id,number,scenes,created_by)
 SELECT $1,coalesce(max(number),0)+1,$2,$3 FROM studio_script_versions WHERE work_id=$1 RETURNING id,number`, w.ID, scenes, actor.UserID).Scan(&v.ID, &v.Number)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE studio_works SET current_script_id=$2 WHERE id=$1", w.ID, v.ID); err != nil {
			return err
		}
		if w.CurrentBoardID == "" {
			return nil
		}
		board, err := storyVersion(ctx, tx, w.ID, w.CurrentBoardID)
		if err != nil || board.ScriptVersionID != expected {
			return err
		}
		old, err := scenesFor(ctx, tx, w.ID, expected)
		if err != nil {
			return err
		}
		next := sceneMap(scenes)
		for i := range board.Shots {
			shot := &board.Shots[i]
			compareScene(shot, old[shot.SceneID], next[shot.SceneID], board.Number+1)
		}
		board.ScriptVersionID = v.ID
		return appendBoard(ctx, tx, w, actor, &board)
	})
	return v, err
}
func (s *Store) SaveStoryboard(ctx context.Context, actor domain.WorkspaceActor, workID, expected, scriptID string, plans []domain.ShotPlan) (domain.StoryboardVersion, error) {
	var b domain.StoryboardVersion
	err := s.withWork(ctx, actor, workID, func(tx pgx.Tx, w domain.Work) error {
		if w.CurrentBoardID != expected {
			return domain.ErrWorkConflict
		}
		next, err := scenesFor(ctx, tx, w.ID, scriptID)
		if err != nil {
			return err
		}
		previous := map[string]domain.Shot{}
		oldScenes := next
		if expected != "" {
			b, err = storyVersion(ctx, tx, w.ID, expected)
			if err != nil {
				return err
			}
			for _, shot := range b.Shots {
				previous[shot.ID] = shot
			}
			if b.ScriptVersionID != scriptID {
				oldScenes, err = scenesFor(ctx, tx, w.ID, b.ScriptVersionID)
				if err != nil {
					return err
				}
			}
		}
		b.ScriptVersionID = scriptID
		b.Shots = make([]domain.Shot, 0, len(plans))
		for _, p := range plans {
			scene, ok := next[p.SceneID]
			if !ok {
				return domain.ErrWorkInput
			}
			if p.CanonID != "" {
				var valid bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM studio_canons c JOIN studio_canon_approvals a ON a.canon_id=c.id WHERE c.workspace_id=$1 AND c.ip_id=$2 AND c.id=$3 AND a.version_id=$4)`, actor.WorkspaceID, w.IPID, p.CanonID, p.CanonVersionID).Scan(&valid); err != nil {
					return err
				}
				if !valid {
					return domain.ErrWorkInput
				}
			}
			shot, exists := previous[p.ID]
			revision := b.Number + 1
			if !exists {
				shot = domain.Shot{Revision: revision, ReviewFields: []string{}}
			} else {
				compareScene(&shot, oldScenes[shot.SceneID], scene, revision)
				if shot.SceneID != p.SceneID {
					markShot(&shot, revision, "visual", "audio", "subtitle")
				}
				if shot.DurationMS != p.DurationMS {
					markShot(&shot, revision, "visual", "audio", "subtitle")
				}
				if shot.Picture != p.Picture || shot.Characters != p.Characters || shot.Framing != p.Framing || shot.CanonVersionID != p.CanonVersionID || shot.CanonID != p.CanonID {
					markShot(&shot, revision, "visual")
				}
				if shot.Sound != p.Sound {
					markShot(&shot, revision, "audio")
				}
				shot.ReviewFields = slices.DeleteFunc(shot.ReviewFields, func(field string) bool { return field == "source" })
			}
			shot.ShotPlan = p
			b.Shots = append(b.Shots, shot)
		}
		return appendBoard(ctx, tx, w, actor, &b)
	})
	return b, err
}
