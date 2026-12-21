package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

func (s *Store) RemixBrief(ctx context.Context, work string) (domain.RemixBrief, error) {
	var b domain.RemixBrief
	err := s.pool.QueryRow(ctx, `SELECT l.remix_rules,l.id,(SELECT coalesce(jsonb_agg(jsonb_build_object('id',v.id,'credit',v.credit,'scope',v.scope) ORDER BY v.id),'[]') FROM studio_asset_versions v
 JOIN studio_asset_policies p ON (v.workspace_id,v.ip_id,v.id)=(p.workspace_id,p.ip_id,p.asset_version_id)
 WHERE v.workspace_id=w.workspace_id AND v.ip_id=w.ip_id AND v.id=ANY(r.asset_ids) AND 'remix'=ANY(p.allowed_purposes) AND l.remix_rules<>'')`+liveRelease+" AND w.id=$1", work).Scan(&b.Rules, &b.Version, &b.Assets)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrReleaseNotFound
	}
	return b, err
}

// Lock release and work before checking the selected asset. All actions recheck the
// publication and the exact permitted input inside their write transaction.
func remixRights(ctx context.Context, tx pgx.Tx, work, release, asset string) (int64, error) {
	var ws, ip string
	err := tx.QueryRow(ctx, "SELECT w.workspace_id,w.ip_id"+liveRelease+" AND w.id=$1 AND l.id=$2 AND l.remix_rules<>'' AND $3=ANY(r.asset_ids) FOR SHARE OF w,l", work, release, asset).Scan(&ws, &ip)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrDeliveryNotReady
	}
	if err != nil {
		return 0, err
	}
	var rev int64
	err = tx.QueryRow(ctx, "SELECT revision FROM studio_asset_policies WHERE workspace_id=$1 AND ip_id=$2 AND asset_version_id=$3 AND 'remix'=ANY(allowed_purposes) FOR SHARE", ws, ip, asset).Scan(&rev)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrDeliveryNotReady
	}
	return rev, err
}

const draftColumns = "revision,release_id,asset_id,title,body,credit"

func readDraft(row pgx.Row) (domain.RemixDraft, error) {
	var d domain.RemixDraft
	err := row.Scan(&d.Revision, &d.ReleaseID, &d.AssetID, &d.Title, &d.Body, &d.Credit)
	return d, err
}
func (s *Store) SaveRemix(ctx context.Context, author, work string, d domain.RemixDraft) (domain.RemixDraft, error) {
	if strings.TrimSpace(d.Title) == "" || strings.TrimSpace(d.Credit) == "" || strings.TrimSpace(d.Body) == "" {
		return d, domain.ErrWorkInput
	}
	var result domain.RemixDraft
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := remixRights(ctx, tx, work, d.ReleaseID, d.AssetID); err != nil {
			return err
		}
		var row pgx.Row
		if d.Revision == 0 {
			row = tx.QueryRow(ctx, `INSERT INTO studio_remix_drafts (work_id,author_id,revision,release_id,asset_id,title,body,credit)
 VALUES($1,$2,1,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING RETURNING `+draftColumns, work, author, d.ReleaseID, d.AssetID, d.Title, d.Body, d.Credit)
		} else {
			row = tx.QueryRow(ctx, `UPDATE studio_remix_drafts SET revision=revision+1,release_id=$3,asset_id=$4,title=$5,body=$6,credit=$7 WHERE work_id=$1 AND author_id=$2 AND revision=$8 RETURNING `+draftColumns, work, author, d.ReleaseID, d.AssetID, d.Title, d.Body, d.Credit, d.Revision)
		}
		var err error
		result, err = readDraft(row)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrWorkConflict
		}
		return err
	})
	return result, err
}
func (s *Store) SubmitRemix(ctx context.Context, author, work string, expected int) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		d, err := readDraft(tx.QueryRow(ctx, "SELECT "+draftColumns+" FROM studio_remix_drafts WHERE work_id=$1 AND author_id=$2 FOR UPDATE", work, author))
		if errors.Is(err, pgx.ErrNoRows) || d.Revision != expected && err == nil {
			return domain.ErrWorkConflict
		}
		if err != nil {
			return err
		}
		rev, err := remixRights(ctx, tx, work, d.ReleaseID, d.AssetID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO studio_remix_submissions(work_id,author_id,revision,release_id,asset_id,title,body,credit,policy_revision)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(work_id,author_id,revision) DO NOTHING`, work, author, d.Revision, d.ReleaseID, d.AssetID, d.Title, d.Body, d.Credit, rev)
		return err
	})
}

const remixInvalid = `(NOT EXISTS (SELECT 1 ` + liveRelease + ` AND l.id=s.release_id AND w.id=s.work_id)
 OR EXISTS (SELECT FROM studio_asset_policy_audit a WHERE a.workspace_id=project.workspace_id AND a.ip_id=project.ip_id AND a.asset_version_id=s.asset_id
 AND a.purpose='remix' AND a.decision='withdraw' AND a.revision>s.policy_revision))`
const submissionFields = `SELECT s.id,s.revision,s.release_id,s.asset_id,s.title,s.body,s.credit,s.status,s.feedback,` + remixInvalid + ` FROM studio_remix_submissions s JOIN studio_works project ON project.id=s.work_id`

func readSubmissions(rows pgx.Rows) ([]domain.RemixSubmission, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.RemixSubmission, error) {
		var s domain.RemixSubmission
		err := row.Scan(&s.ID, &s.Revision, &s.ReleaseID, &s.AssetID, &s.Title, &s.Body, &s.Credit, &s.Status, &s.Feedback, &s.NeedsReview)
		return s, err
	})
}
func (s *Store) RemixDesk(ctx context.Context, author, work string) (domain.RemixDesk, error) {
	var out domain.RemixDesk
	d, err := readDraft(s.pool.QueryRow(ctx, "SELECT "+draftColumns+" FROM studio_remix_drafts WHERE work_id=$1 AND author_id=$2", work, author))
	if err == nil {
		out.Draft = &d
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	rows, err := s.pool.Query(ctx, submissionFields+" WHERE s.work_id=$1 AND s.author_id=$2 ORDER BY s.revision DESC", work, author)
	if err != nil {
		return out, err
	}
	out.Submissions, err = readSubmissions(rows)
	return out, err
}
func (s *Store) ReviewList(ctx context.Context, actor domain.WorkspaceActor, ip, work string) ([]domain.RemixSubmission, error) {
	var subs []domain.RemixSubmission
	err := s.withIPAccess(ctx, actor, ip, true, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, submissionFields+" WHERE project.workspace_id=$1 AND project.ip_id=$2 AND s.work_id=$3 ORDER BY s.submitted_at DESC", actor.WorkspaceID, ip, work)
		if err != nil {
			return err
		}
		subs, err = readSubmissions(rows)
		return err
	})
	return subs, err
}
func (s *Store) ReviewRemix(ctx context.Context, actor domain.WorkspaceActor, ip, work, id, status, feedback string) error {
	feedback = strings.TrimSpace(feedback)
	if status != "approved" && status != "returned" && status != "published" || status == "returned" && feedback == "" {
		return domain.ErrWorkInput
	}
	return s.withIPAccess(ctx, actor, ip, true, func(tx pgx.Tx) error {
		var release, asset, old string
		var invalid bool
		err := tx.QueryRow(ctx, `SELECT s.release_id,s.asset_id,s.status,`+remixInvalid+` FROM studio_remix_submissions s JOIN studio_works project ON project.id=s.work_id
 WHERE project.workspace_id=$1 AND project.ip_id=$2 AND s.work_id=$3 AND s.id=$4 FOR UPDATE OF s`, actor.WorkspaceID, ip, work, id).Scan(&release, &asset, &old, &invalid)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrWorkNotFound
		}
		if err != nil {
			return err
		}
		if status == "returned" {
			if old == "returned" {
				return domain.ErrWorkConflict
			}
		} else {
			if status == "approved" && old != "submitted" || status == "published" && old != "approved" {
				return domain.ErrWorkConflict
			}
			if invalid {
				return domain.ErrDeliveryNotReady
			}
			if _, err = remixRights(ctx, tx, work, release, asset); err != nil {
				return err
			}
			// The asset policy is now locked. Detect a revoke-and-regrant that
			// committed after the submission row was first read.
			err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM studio_asset_policy_audit a JOIN studio_remix_submissions s ON s.id=$1
                WHERE a.workspace_id=$2 AND a.ip_id=$3 AND a.asset_version_id=s.asset_id
                AND a.purpose='remix' AND a.decision='withdraw' AND a.revision>s.policy_revision)`, id, actor.WorkspaceID, ip).Scan(&invalid)
			if err != nil {
				return err
			}
			if invalid {
				return domain.ErrDeliveryNotReady
			}
		}
		_, err = tx.Exec(ctx, "UPDATE studio_remix_submissions SET status=$2,feedback=CASE WHEN $3='' THEN feedback ELSE $3 END,reviewer_id=$4 WHERE id=$1", id, status, feedback, actor.UserID)
		return err
	})
}
func (s *Store) PublicRemixes(ctx context.Context, work string) ([]domain.PublicRemix, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.nickname,s.asset_id,s.id,s.title,s.body,s.credit,v.credit,s.release_id FROM studio_remix_submissions s JOIN accounts a ON a.id=s.author_id JOIN studio_works project ON project.id=s.work_id
 JOIN studio_asset_versions v ON (v.workspace_id,v.ip_id,v.id)=(project.workspace_id,project.ip_id,s.asset_id)
 WHERE s.work_id=$1 AND s.status='published' AND NOT `+remixInvalid+` ORDER BY s.submitted_at DESC`, work)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.PublicRemix])
}

func (s *Store) RemixObject(ctx context.Context, work, release, asset string) (domain.AssetObject, error) {
	var o domain.AssetObject
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := remixRights(ctx, tx, work, release, asset); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT u.object_key,v.object_version,v.content_type,v.size_bytes FROM studio_works w JOIN studio_asset_versions v
 ON v.workspace_id=w.workspace_id AND v.ip_id=w.ip_id JOIN studio_asset_uploads u ON (u.workspace_id,u.ip_id,u.id)=(v.workspace_id,v.ip_id,v.id)
 WHERE w.id=$1 AND v.id=$2`, work, asset).Scan(&o.Key, &o.Version, &o.ContentType, &o.Size)
	})
	return o, err
}
