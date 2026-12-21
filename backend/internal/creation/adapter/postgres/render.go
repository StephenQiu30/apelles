package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

const jobFields = "id,board_id,status,queued_at,started_at,finished_at,notes"

func scanJob(row pgx.Row) (domain.RenderJob, error) {
	var j domain.RenderJob
	err := row.Scan(&j.ID, &j.BoardID, &j.Status, &j.QueuedAt, &j.StartedAt, &j.FinishedAt, &j.Notes)
	return j, err
}

// renderAssets locks permission rows for the short validation transaction.
func renderAssets(ctx context.Context, tx pgx.Tx, workspace, ip string, ids []string, purposes []string) (map[string]domain.AssetObject, error) {
	rows, err := tx.Query(ctx, `SELECT v.id,u.object_key,v.object_version,v.content_type,v.size_bytes
 FROM studio_asset_versions v JOIN studio_asset_uploads u USING(workspace_id,ip_id,id)
 JOIN studio_asset_policies p ON (p.workspace_id,p.ip_id,p.asset_version_id)=(v.workspace_id,v.ip_id,v.id)
 WHERE v.workspace_id=$1 AND v.ip_id=$2 AND v.id=ANY($3) AND p.allowed_purposes @> $4::text[] ORDER BY v.id FOR SHARE OF p`, workspace, ip, ids, purposes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	objects := map[string]domain.AssetObject{}
	for rows.Next() {
		var id string
		var o domain.AssetObject
		if err := rows.Scan(&id, &o.Key, &o.Version, &o.ContentType, &o.Size); err != nil {
			return nil, err
		}
		objects[id] = o
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, ok := objects[id]; !ok {
			return nil, domain.ErrDeliveryNotReady
		}
	}
	return objects, nil
}
func prepareShots(ctx context.Context, tx pgx.Tx, ws, ip string, shots []domain.Shot) ([]string, []domain.RenderInput, error) {
	var ids []string
	total := 0
	for _, shot := range shots {
		if shot.DurationMS < 1 || len(shot.ReviewFields) > 0 || shot.VisualAssetID == "" || shot.AudioAssetID == "" || strings.TrimSpace(shot.Subtitle) == "" {
			return nil, nil, domain.ErrDeliveryNotReady
		}
		ids = append(ids, shot.VisualAssetID, shot.AudioAssetID)
		total += shot.DurationMS
	}
	if len(ids) == 0 || total > 300000 {
		return nil, nil, domain.ErrDeliveryNotReady
	}
	objects, err := renderAssets(ctx, tx, ws, ip, ids, []string{"production"})
	if err != nil {
		return nil, nil, err
	}
	var inputs []domain.RenderInput
	for _, shot := range shots {
		im, au := objects[shot.VisualAssetID], objects[shot.AudioAssetID]
		if !strings.HasPrefix(im.ContentType, "image/") || !strings.HasPrefix(au.ContentType, "audio/") {
			return nil, nil, domain.ErrDeliveryNotReady
		}
		inputs = append(inputs, domain.RenderInput{Image: im, Audio: au, DurationMS: shot.DurationMS, Subtitle: shot.Subtitle})
	}
	return ids, inputs, nil
}
func (s *Store) Freeze(ctx context.Context, actor domain.WorkspaceActor, ip, workID, boardID string, notes map[string]string) (domain.RenderJob, error) {
	var j domain.RenderJob
	err := s.withIPAccess(ctx, actor, ip, true, func(tx pgx.Tx) error {
		w, b, err := s.LockStoryboard(ctx, tx, actor, workID, boardID)
		if err != nil {
			return err
		}
		if w.IPID != ip {
			return domain.ErrMembershipNotFound
		}
		allowed := map[string]bool{}
		for _, shot := range b.Shots {
			allowed[shot.ID] = true
		}
		for id, note := range notes {
			if !allowed[id] || len([]rune(note)) > 500 {
				return domain.ErrWorkInput
			}
		}
		if notes == nil {
			notes = map[string]string{}
		}
		ids, _, err := prepareShots(ctx, tx, actor.WorkspaceID, ip, b.Shots)
		if err != nil {
			return err
		}
		j, err = scanJob(tx.QueryRow(ctx, `INSERT INTO studio_renders(work_id,board_id,reviewer_id,asset_ids,notes) VALUES ($1,$2,$3,$4,$5)
 ON CONFLICT(work_id,board_id) DO UPDATE SET status=CASE WHEN studio_renders.status='failed' THEN 'queued' ELSE studio_renders.status END,
 queued_at=CASE WHEN studio_renders.status='failed' THEN now() ELSE studio_renders.queued_at END,
 finished_at=CASE WHEN studio_renders.status='failed' THEN NULL ELSE studio_renders.finished_at END
 RETURNING `+jobFields, workID, boardID, actor.UserID, ids, notes))
		return err
	})
	return j, err
}
func (s *Store) Jobs(ctx context.Context, actor domain.WorkspaceActor, ip, workID string) ([]domain.RenderJob, error) {
	var result []domain.RenderJob
	err := s.withIPAccess(ctx, actor, ip, false, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT r.id,r.board_id,r.status,r.queued_at,r.started_at,r.finished_at,r.notes FROM studio_renders r
 JOIN studio_works w ON w.id=r.work_id WHERE w.id=$1 AND w.ip_id=$2 AND w.workspace_id=$3 ORDER BY r.queued_at DESC`, workID, ip, actor.WorkspaceID)
		if err != nil {
			return err
		}
		result, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.RenderJob, error) { return scanJob(row) })
		return err
	})
	return result, err
}
func (s *Store) ClaimRender(ctx context.Context) (*domain.RenderAttempt, error) {
	var a domain.RenderAttempt
	err := s.pool.QueryRow(ctx, `WITH candidate AS (
 SELECT id FROM studio_renders WHERE status='queued' OR (status='running' AND started_at<now()-interval '6 minutes')
 ORDER BY queued_at LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE studio_renders r SET attempt=gen_random_uuid()::text,started_at=now(),finished_at=NULL,status='running'
 FROM candidate c,studio_works w WHERE r.id=c.id AND w.id=r.work_id
 RETURNING r.id,r.work_id,w.workspace_id,w.ip_id,r.reviewer_id,r.board_id,r.attempt`).Scan(&a.JobID, &a.WorkID, &a.WorkspaceID, &a.IPID, &a.ReviewerID, &a.BoardID, &a.Token)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}
func (s *Store) RenderInputs(ctx context.Context, a domain.RenderAttempt) ([]domain.RenderInput, error) {
	var inputs []domain.RenderInput
	err := s.withIPAccess(ctx, domain.WorkspaceActor{WorkspaceID: a.WorkspaceID, UserID: a.ReviewerID}, a.IPID, true, func(tx pgx.Tx) error {
		var shots []domain.Shot
		err := tx.QueryRow(ctx, `SELECT s.shots FROM studio_storyboard_versions s JOIN studio_renders r USING(work_id)
 WHERE r.id=$1 AND r.status='running' AND r.attempt=$2 AND s.id=r.board_id`, a.JobID, a.Token).Scan(&shots)
		if err != nil {
			return err
		}
		_, inputs, err = prepareShots(ctx, tx, a.WorkspaceID, a.IPID, shots)
		return err
	})
	return inputs, err
}
func (s *Store) FinishRender(ctx context.Context, a domain.RenderAttempt, key, version string, size int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE studio_renders SET status=CASE WHEN $4='' THEN 'failed' ELSE 'ready' END,
 object_key=NULLIF($3,''),object_version=NULLIF($4,''),size_bytes=$5,finished_at=now()
 WHERE id=$1 AND attempt=$2 AND status='running'`, a.JobID, a.Token, key, version, size)
	return err
}
func (s *Store) StudioArtifact(ctx context.Context, actor domain.WorkspaceActor, ip, workID, renderID string) (domain.AssetObject, error) {
	var o domain.AssetObject
	err := s.withIPAccess(ctx, actor, ip, false, func(tx pgx.Tx) error {
		var ids []string
		err := tx.QueryRow(ctx, `SELECT r.object_key,r.object_version,r.size_bytes,r.asset_ids FROM studio_renders r JOIN studio_works w ON w.id=r.work_id
 WHERE w.workspace_id=$1 AND w.ip_id=$2 AND w.id=$3 AND r.id=$4 AND r.status='ready'`, actor.WorkspaceID, ip, workID, renderID).Scan(&o.Key, &o.Version, &o.Size, &ids)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrDeliveryNotReady
		}
		if err != nil {
			return err
		}
		_, err = renderAssets(ctx, tx, actor.WorkspaceID, ip, ids, []string{"production"})
		return err
	})
	return o, err
}
