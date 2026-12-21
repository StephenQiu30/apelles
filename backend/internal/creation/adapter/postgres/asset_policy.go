package postgres

import (
	"context"
	"errors"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

const assetPolicyFields = "asset_version_id, revision, allowed_purposes"

func readAssetPolicy(row pgx.Row) (domain.AssetPolicy, error) {
	var item domain.AssetPolicy
	err := row.Scan(&item.AssetVersionID, &item.Revision, &item.AllowedPurposes)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AssetPolicy{}, domain.ErrMembershipNotFound
	}
	return item, err
}

func (s *Store) GetAssetPolicy(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID string) (domain.AssetPolicy, error) {
	return readAssetPolicy(s.pool.QueryRow(ctx, `SELECT `+assetPolicyFields+` FROM studio_asset_policies a
		JOIN studio_ips p ON p.workspace_id=a.workspace_id AND p.id=a.ip_id
		JOIN workspace_members w ON w.workspace_id=p.workspace_id AND w.user_id=p.owner_id AND w.revoked_at IS NULL
		WHERE a.workspace_id=$1 AND p.owner_id=$2 AND a.ip_id=$3 AND a.asset_version_id=$4`,
		actor.WorkspaceID, actor.UserID, ipID, versionID))
}

// SetAssetPurpose serializes changes to the license and commits the decision with its audit event.
func (s *Store) SetAssetPurpose(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID, purpose, decision string, expectedRevision int64) (domain.AssetPolicy, error) {
	var updated domain.AssetPolicy
	err := s.withIPAccess(ctx, actor, ipID, true, func(tx pgx.Tx) error {
		current, err := readAssetPolicy(tx.QueryRow(ctx, `SELECT `+assetPolicyFields+` FROM studio_asset_policies
			WHERE workspace_id=$1 AND ip_id=$2 AND asset_version_id=$3 FOR UPDATE`, actor.WorkspaceID, ipID, versionID))
		if err != nil {
			return err
		}
		if current.Revision != expectedRevision {
			return application.ErrAssetPolicyConflict
		}
		updated, err = readAssetPolicy(tx.QueryRow(ctx, `UPDATE studio_asset_policies SET revision=revision+1,
			allowed_purposes=CASE WHEN $5='withdraw' THEN array_remove(allowed_purposes,$4)
				WHEN $4=ANY(allowed_purposes) THEN allowed_purposes ELSE array_append(allowed_purposes,$4) END
			WHERE workspace_id=$1 AND ip_id=$2 AND asset_version_id=$3 RETURNING `+assetPolicyFields,
			actor.WorkspaceID, ipID, versionID, purpose, decision))
		if err != nil {
			return err
		}
		var withdrawalCursor *int64
		if decision == "withdraw" {
			// A sequence can commit out of order. Hold this workspace row until
			// commit, then read the previous writer in a new READ COMMITTED statement.
			if _, err := tx.Exec(ctx, "SELECT id FROM workspaces WHERE id=$1 FOR NO KEY UPDATE", actor.WorkspaceID); err != nil {
				return err
			}
			var cursor int64
			if err := tx.QueryRow(ctx, `SELECT coalesce(max(withdrawal_cursor),0)+1 FROM studio_asset_policy_audit
				WHERE workspace_id=$1 AND withdrawal_cursor IS NOT NULL`, actor.WorkspaceID).Scan(&cursor); err != nil {
				return err
			}
			withdrawalCursor = &cursor
		}
		_, err = tx.Exec(ctx, `INSERT INTO studio_asset_policy_audit
			(workspace_id,ip_id,asset_version_id,revision,purpose,decision,actor_id,withdrawal_cursor) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			actor.WorkspaceID, ipID, versionID, updated.Revision, purpose, decision, actor.UserID, withdrawalCursor)
		return err
	})
	return updated, err
}

func (s *Store) AssetPolicyAudit(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID string) ([]domain.PolicyEvent, error) {
	var events []domain.PolicyEvent
	err := s.withIPAccess(ctx, actor, ipID, true, func(tx pgx.Tx) error {
		if _, err := readAssetPolicy(tx.QueryRow(ctx, `SELECT `+assetPolicyFields+` FROM studio_asset_policies
			WHERE workspace_id=$1 AND ip_id=$2 AND asset_version_id=$3`, actor.WorkspaceID, ipID, versionID)); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT asset_version_id,revision,purpose,decision,actor_id,created_at FROM studio_asset_policy_audit
			WHERE workspace_id=$1 AND ip_id=$2 AND asset_version_id=$3 ORDER BY revision DESC`, actor.WorkspaceID, ipID, versionID)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[domain.PolicyEvent])
		return err
	})
	return events, err
}

// AuthorizeAsset deliberately returns only the decision for one use, never other grants or private metadata.
func (s *Store) AuthorizeAsset(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID, purpose string) (domain.AssetAuthorization, error) {
	var auth domain.AssetAuthorization
	err := s.pool.QueryRow(ctx, `SELECT a.asset_version_id,$5::text,a.revision,v.title FROM studio_asset_policies a
		JOIN studio_asset_versions v ON (v.workspace_id,v.ip_id,v.id)=(a.workspace_id,a.ip_id,a.asset_version_id)
		JOIN (`+visibleIPs+` AND p.id=$3) project ON project.id=a.ip_id
		WHERE a.workspace_id=$1 AND a.ip_id=$3 AND a.asset_version_id=$4 AND $5=ANY(a.allowed_purposes)`,
		actor.WorkspaceID, actor.UserID, ipID, versionID, purpose).Scan(&auth.AssetVersionID, &auth.Purpose, &auth.Revision, &auth.Title)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AssetAuthorization{}, domain.ErrMembershipNotFound
	}
	return auth, err
}

func (s *Store) PublicAssetAttribution(ctx context.Context, workspaceID, ipID, versionID string) (domain.AssetAttribution, error) {
	var attribution domain.AssetAttribution
	err := s.pool.QueryRow(ctx, `SELECT v.credit,v.scope FROM studio_asset_versions v
		JOIN studio_asset_policies a ON (a.workspace_id,a.ip_id,a.asset_version_id)=(v.workspace_id,v.ip_id,v.id)
		WHERE v.workspace_id=$1 AND v.ip_id=$2 AND v.id=$3 AND 'public_browse'=ANY(a.allowed_purposes)`,
		workspaceID, ipID, versionID).Scan(&attribution.Credit, &attribution.Scope)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AssetAttribution{}, application.ErrAttributionNotFound
	}
	return attribution, err
}

func (s *Store) CheckOpenAssetUse(ctx context.Context, workspaceID, ipID, versionID, purpose string) (int64, bool, error) {
	var revision int64
	err := s.pool.QueryRow(ctx, `SELECT revision FROM studio_asset_policies
		WHERE workspace_id=$1 AND ip_id=$2 AND asset_version_id=$3 AND $4=ANY(allowed_purposes)`,
		workspaceID, ipID, versionID, purpose).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return revision, err == nil, err
}

func (s *Store) ReadAssetWithdrawals(ctx context.Context, workspaceID string, after int64, limit int) ([]domain.AssetWithdrawal, error) {
	rows, err := s.pool.Query(ctx, `SELECT withdrawal_cursor,workspace_id,ip_id,asset_version_id,revision,purpose
		FROM studio_asset_policy_audit WHERE workspace_id=$1 AND withdrawal_cursor>$2
		ORDER BY withdrawal_cursor LIMIT $3`, workspaceID, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.AssetWithdrawal])
}
