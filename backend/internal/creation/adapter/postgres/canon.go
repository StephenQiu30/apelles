package postgres

import (
	"context"
	"errors"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

const canonVersionFields = `v.id,v.number,v.content,v.created_by,v.created_at,coalesce(a.approved_by,''),a.approved_at`

const canonVersionTables = ` FROM studio_canons c
 JOIN studio_canon_versions v ON v.canon_id=c.id
 LEFT JOIN studio_canon_approvals a ON a.canon_id=c.id AND a.version_id=v.id
 WHERE c.workspace_id=$1 AND c.ip_id=$2`

func versionFields(v *domain.CanonVersion) []any {
	return []any{&v.ID, &v.Number, &v.Content, &v.CreatedBy, &v.CreatedAt, &v.ApprovedBy, &v.ApprovedAt}
}

func canonReadError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrCanonNotFound
	}
	return err
}

// ListCanons reads settings and their draft and approval histories in one snapshot.
func (s *Store) ListCanons(ctx context.Context, actor domain.WorkspaceActor, ipID string) ([]domain.Canon, error) {
	items := []domain.Canon{}
	err := s.withIPAccess(ctx, actor, ipID, false, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.id,c.kind,c.title,coalesce(c.current_version_id,''),`+canonVersionFields+
			canonVersionTables+` ORDER BY c.created_at DESC,c.id,v.number DESC`, actor.WorkspaceID, ipID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c domain.Canon
			var v domain.CanonVersion
			fields := []any{&c.ID, &c.Kind, &c.Title, &c.CurrentVersionID}
			if err := rows.Scan(append(fields, versionFields(&v)...)...); err != nil {
				return err
			}
			if len(items) == 0 || items[len(items)-1].ID != c.ID {
				items = append(items, c)
			}
			item := &items[len(items)-1]
			item.Versions = append(item.Versions, v)
		}
		return rows.Err()
	})
	return items, err
}

// CreateCanon inserts the entry and its first draft atomically.
func (s *Store) CreateCanon(ctx context.Context, actor domain.WorkspaceActor, ipID, kind, title, content string) (domain.Canon, error) {
	c := domain.Canon{Kind: kind, Title: title}
	err := s.withIPAccess(ctx, actor, ipID, false, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO studio_canons(workspace_id,ip_id,kind,title)
 VALUES ($1,$2,$3,$4) RETURNING id`, actor.WorkspaceID, ipID, kind, title).Scan(&c.ID); err != nil {
			return err
		}
		v, err := insertCanonVersion(ctx, tx, c.ID, actor.UserID, content)
		c.Versions = []domain.CanonVersion{v}
		return err
	})
	return c, err
}

// insertCanonVersion requires a new entry or the entry's write lock.
func insertCanonVersion(ctx context.Context, tx pgx.Tx, canonID, userID, content string) (domain.CanonVersion, error) {
	var v domain.CanonVersion
	err := tx.QueryRow(ctx, `INSERT INTO studio_canon_versions(canon_id,number,content,created_by)
 SELECT $1,coalesce(max(number),0)+1,$2,$3 FROM studio_canon_versions WHERE canon_id=$1
 RETURNING id,number,content,created_by,created_at`, canonID, content, userID).
		Scan(&v.ID, &v.Number, &v.Content, &v.CreatedBy, &v.CreatedAt)
	return v, err
}

// CreateCanonVersion serializes numbering for concurrent submissions to one entry.
func (s *Store) CreateCanonVersion(ctx context.Context, actor domain.WorkspaceActor, ipID, canonID, content string) (domain.CanonVersion, error) {
	var v domain.CanonVersion
	err := s.withIPAccess(ctx, actor, ipID, false, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, `SELECT id FROM studio_canons
 WHERE workspace_id=$1 AND ip_id=$2 AND id=$3 FOR UPDATE`, actor.WorkspaceID, ipID, canonID).Scan(&id); err != nil {
			return canonReadError(err)
		}
		var err error
		v, err = insertCanonVersion(ctx, tx, id, actor.UserID, content)
		return err
	})
	return v, err
}

// ApproveCanon commits the review record only if the conditional pointer update succeeds.
func (s *Store) ApproveCanon(ctx context.Context, actor domain.WorkspaceActor, ipID, canonID, versionID, expectedCurrentID string) (domain.CanonVersion, error) {
	var v domain.CanonVersion
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		grant, err := lockIPGrant(ctx, tx, actor, ipID)
		if err != nil {
			return err
		}
		if !grant.canApproveCanon {
			return domain.ErrMembershipNotFound
		}
		err = tx.QueryRow(ctx, `SELECT `+canonVersionFields+canonVersionTables+
			` AND c.id=$3 AND v.id=$4`, actor.WorkspaceID, ipID, canonID, versionID).Scan(versionFields(&v)...)
		if err != nil {
			return canonReadError(err)
		}
		err = tx.QueryRow(ctx, `INSERT INTO studio_canon_approvals(canon_id,version_id,approved_by)
 VALUES ($1,$2,$3) ON CONFLICT DO NOTHING RETURNING approved_by,approved_at`, canonID, versionID, actor.UserID).
			Scan(&v.ApprovedBy, &v.ApprovedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrCanonConflict
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE studio_canons SET current_version_id=$4
 WHERE workspace_id=$1 AND ip_id=$2 AND id=$3 AND current_version_id IS NOT DISTINCT FROM nullif($5,'')`,
			actor.WorkspaceID, ipID, canonID, versionID, expectedCurrentID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.ErrCanonConflict
		}
		return nil
	})
	return v, err
}

const canonReferenceQuery = `SELECT c.id,c.kind,c.title,` + canonVersionFields + canonVersionTables + ` AND a.version_id IS NOT NULL`

func readCanonReference(row pgx.Row) (domain.CanonReference, error) {
	var ref domain.CanonReference
	fields := []any{&ref.CanonID, &ref.Kind, &ref.Title}
	err := row.Scan(append(fields, versionFields(&ref.Version)...)...)
	return ref, canonReadError(err)
}

// ListConfirmedCanons exposes only the approved version currently selected on each entry.
func (s *Store) ListConfirmedCanons(ctx context.Context, actor domain.WorkspaceActor, ipID string) ([]domain.CanonReference, error) {
	var refs []domain.CanonReference
	err := s.withIPAccess(ctx, actor, ipID, false, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, canonReferenceQuery+` AND v.id=c.current_version_id ORDER BY c.created_at DESC,c.id`, actor.WorkspaceID, ipID)
		if err != nil {
			return err
		}
		refs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.CanonReference, error) {
			return readCanonReference(row)
		})
		return err
	})
	return refs, err
}

// ReadCanon resolves the exact historical version and verifies it was approved.
func (s *Store) ReadCanon(ctx context.Context, actor domain.WorkspaceActor, ipID, canonID, versionID string) (domain.CanonReference, error) {
	var ref domain.CanonReference
	err := s.withIPAccess(ctx, actor, ipID, false, func(tx pgx.Tx) error {
		var err error
		ref, err = readCanonReference(tx.QueryRow(ctx, canonReferenceQuery+` AND c.id=$3 AND v.id=$4`, actor.WorkspaceID, ipID, canonID, versionID))
		return err
	})
	return ref, err
}

// SetCanonReviewer changes only an existing assignment. A new assignment always
// starts without review rights, including when a removed member is re-assigned.
func (s *Store) SetCanonReviewer(ctx context.Context, actor domain.WorkspaceActor, ipID, userID string, granted bool) error {
	return s.withIPAccess(ctx, actor, ipID, true, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE studio_ip_members m SET can_approve_canon=$4
 WHERE m.workspace_id=$1 AND m.ip_id=$2 AND m.user_id=$3 AND EXISTS (
 SELECT 1 FROM workspace_members w WHERE w.workspace_id=$1 AND w.user_id=$3
 AND (NOT $4 OR w.revoked_at IS NULL) FOR SHARE OF w)`, actor.WorkspaceID, ipID, userID, granted)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.ErrMembershipNotFound
		}
		return nil
	})
}
