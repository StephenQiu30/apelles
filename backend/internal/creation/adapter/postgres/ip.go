package postgres

import (
	"context"
	"errors"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

// visibleIPs applies workspace and IP membership to list and detail reads alike.
const visibleIPs = `SELECT p.id, p.title, CASE WHEN p.owner_id=$2 THEN 'owner' ELSE 'member' END,
 p.owner_id=$2 OR coalesce(m.can_approve_canon,false)
 FROM studio_ips p
 JOIN workspace_members w ON w.workspace_id=p.workspace_id AND w.user_id=$2 AND w.revoked_at IS NULL
 LEFT JOIN studio_ip_members m ON m.workspace_id=p.workspace_id AND m.ip_id=p.id AND m.user_id=$2
 WHERE p.workspace_id=$1 AND (p.owner_id=$2 OR m.user_id IS NOT NULL)`

// List returns the projects visible to this workspace member.
func (s *Store) List(ctx context.Context, actor domain.WorkspaceActor) ([]domain.IP, error) {
	rows, err := s.pool.Query(ctx, visibleIPs+" ORDER BY p.created_at DESC, p.id", actor.WorkspaceID, actor.UserID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.IP])
}

// Get reads one visible project.
func (s *Store) Get(ctx context.Context, actor domain.WorkspaceActor, id string) (domain.IP, error) {
	return readIP(s.pool.QueryRow(ctx, visibleIPs+" AND p.id=$3", actor.WorkspaceID, actor.UserID, id))
}

func readIP(row pgx.Row) (domain.IP, error) {
	var ip domain.IP
	err := row.Scan(&ip.ID, &ip.Title, &ip.Role, &ip.CanApproveCanon)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrMembershipNotFound
	}
	return ip, err
}

// Create records the workspace owner as the first project owner.
func (s *Store) Create(ctx context.Context, actor domain.WorkspaceActor, title string) (domain.IP, error) {
	return readIP(s.pool.QueryRow(ctx, `INSERT INTO studio_ips (workspace_id,owner_id,title)
 SELECT workspace_id,user_id,$3 FROM workspace_members WHERE workspace_id=$1 AND user_id=$2
 AND role='owner' AND revoked_at IS NULL FOR SHARE
 RETURNING id,title,'owner',true`, actor.WorkspaceID, actor.UserID, title))
}

// Candidates lists assignable workspace members and their current IP membership.
func (s *Store) Candidates(ctx context.Context, actor domain.WorkspaceActor, id string) ([]domain.Candidate, error) {
	rows, err := s.pool.Query(ctx, `SELECT w.user_id, m.user_id IS NOT NULL, coalesce(m.can_approve_canon,false)
 FROM studio_ips p JOIN workspace_members owner ON owner.workspace_id=p.workspace_id AND owner.user_id=p.owner_id
 JOIN workspace_members w ON w.workspace_id=p.workspace_id AND w.user_id<>p.owner_id AND w.revoked_at IS NULL
 LEFT JOIN studio_ip_members m ON m.workspace_id=w.workspace_id AND m.ip_id=p.id AND m.user_id=w.user_id
 WHERE p.workspace_id=$1 AND p.id=$3 AND p.owner_id=$2 AND owner.revoked_at IS NULL ORDER BY w.user_id`, actor.WorkspaceID, actor.UserID, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Candidate, error) {
		var v domain.Candidate
		err := row.Scan(&v.UserID, &v.Assigned, &v.CanApproveCanon)
		return v, err
	})
}

// SetMember serializes membership changes for the IP. Workspace revocation
// cannot race a new grant past the active owner or recipient check.
func (s *Store) SetMember(ctx context.Context, actor domain.WorkspaceActor, id, userID string, assigned bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var allowed bool
	err = tx.QueryRow(ctx, `SELECT true FROM studio_ips p
 JOIN workspace_members owner ON owner.workspace_id=p.workspace_id AND owner.user_id=p.owner_id
 JOIN workspace_members target ON target.workspace_id=p.workspace_id AND target.user_id=$4
 WHERE p.workspace_id=$1 AND p.owner_id=$2 AND p.id=$3 AND owner.revoked_at IS NULL
 AND target.user_id<>p.owner_id AND (NOT $5 OR target.revoked_at IS NULL)
 FOR UPDATE OF p FOR SHARE OF owner,target`, actor.WorkspaceID, actor.UserID, id, userID, assigned).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrMembershipNotFound
	}
	if err != nil {
		return err
	}
	if assigned {
		_, err = tx.Exec(ctx, "INSERT INTO studio_ip_members(workspace_id,ip_id,user_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING", actor.WorkspaceID, id, userID)
	} else {
		_, err = tx.Exec(ctx, "DELETE FROM studio_ip_members WHERE workspace_id=$1 AND ip_id=$2 AND user_id=$3", actor.WorkspaceID, id, userID)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
