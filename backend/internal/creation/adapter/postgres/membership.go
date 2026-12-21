// Package postgres implements production workspace storage.
package postgres

import (
	"context"
	"errors"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store manages projects and workspace memberships in PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore builds creation storage on the shared pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// ActiveRole reads the current role for a workspace member.
func (s *Store) ActiveRole(ctx context.Context, workspaceID, userID string) (domain.Role, error) {
	var role domain.Role
	err := s.pool.QueryRow(ctx, `SELECT role FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND revoked_at IS NULL`, workspaceID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrMembershipNotFound
	}
	return role, err
}

type ipGrant struct {
	role            domain.Role
	canApproveCanon bool
}

// lockIPGrant holds the caller's active grants through the transaction. SetMember
// locks the same IP before changing assignments. Read the assignment only after
// acquiring the IP lock so a concurrent revocation is observed.
func lockIPGrant(ctx context.Context, tx pgx.Tx, actor domain.WorkspaceActor, ipID string) (ipGrant, error) {
	var owner bool
	err := tx.QueryRow(ctx, `SELECT p.owner_id=$2 FROM studio_ips p
 JOIN workspace_members w ON w.workspace_id=p.workspace_id AND w.user_id=$2
 WHERE p.workspace_id=$1 AND p.id=$3 AND w.revoked_at IS NULL
 FOR SHARE OF p,w`, actor.WorkspaceID, actor.UserID, ipID).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return ipGrant{}, domain.ErrMembershipNotFound
	}
	if err != nil {
		return ipGrant{}, err
	}
	if owner {
		return ipGrant{role: "owner", canApproveCanon: true}, nil
	}
	var canApprove bool
	err = tx.QueryRow(ctx, `SELECT can_approve_canon FROM studio_ip_members
 WHERE workspace_id=$1 AND ip_id=$2 AND user_id=$3 FOR SHARE`, actor.WorkspaceID, ipID, actor.UserID).Scan(&canApprove)
	if errors.Is(err, pgx.ErrNoRows) {
		return ipGrant{}, domain.ErrMembershipNotFound
	}
	return ipGrant{role: "member", canApproveCanon: canApprove}, err
}

func lockIPAccess(ctx context.Context, tx pgx.Tx, actor domain.WorkspaceActor, ipID string) (domain.Role, error) {
	grant, err := lockIPGrant(ctx, tx, actor, ipID)
	return grant.role, err
}

func (s *Store) withIPAccess(ctx context.Context, actor domain.WorkspaceActor, ipID string, ownerOnly bool, perform func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		role, err := lockIPAccess(ctx, tx, actor, ipID)
		if err != nil {
			return err
		}
		if ownerOnly && role != "owner" {
			return domain.ErrMembershipNotFound
		}
		return perform(tx)
	})
}
