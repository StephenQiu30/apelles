package postgres

import (
	"context"
	"errors"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

func assetAccessError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrMembershipNotFound
	}
	return err
}

// CreateAssetUpload binds a new key to the authorized user and project.
func (s *Store) CreateAssetUpload(ctx context.Context, actor domain.WorkspaceActor, ipID string, upload domain.AssetUpload) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := lockIPAccess(ctx, tx, actor, ipID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO studio_asset_uploads(workspace_id,ip_id,id,user_id,object_key,title,content_type,size_bytes,sha256,expires_at)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, actor.WorkspaceID, ipID, upload.ID, actor.UserID, upload.ObjectKey, upload.Title, upload.ContentType, upload.Size, upload.SHA256, upload.ExpiresAt)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const assetColumns = "v.id,v.title,v.content_type,v.size_bytes,v.created_at,v.source,v.credit,v.scope"

func scanAsset(row pgx.Row) (domain.AssetVersion, error) {
	var v domain.AssetVersion
	err := row.Scan(&v.ID, &v.Title, &v.ContentType, &v.Size, &v.CreatedAt, &v.Source, &v.Credit, &v.Scope)
	return v, err
}

// AssetUpload requires current membership and ownership even for retries.
func (s *Store) AssetUpload(ctx context.Context, actor domain.WorkspaceActor, ipID, uploadID string) (domain.AssetUpload, *domain.AssetVersion, error) {
	var u domain.AssetUpload
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return u, nil, err
	}
	defer tx.Rollback(ctx)
	role, err := lockIPAccess(ctx, tx, actor, ipID)
	if err != nil {
		return u, nil, err
	}
	err = tx.QueryRow(ctx, `SELECT id,object_key,title,content_type,size_bytes,sha256,expires_at FROM studio_asset_uploads
	 WHERE workspace_id=$1 AND ip_id=$2 AND id=$3 AND user_id=$4`, actor.WorkspaceID, ipID, uploadID, actor.UserID).
		Scan(&u.ID, &u.ObjectKey, &u.Title, &u.ContentType, &u.Size, &u.SHA256, &u.ExpiresAt)
	if err != nil {
		return u, nil, assetAccessError(err)
	}
	v, err := scanAsset(tx.QueryRow(ctx, "SELECT "+assetColumns+` FROM studio_asset_versions v
	 WHERE v.workspace_id=$1 AND v.ip_id=$2 AND v.id=$3`, actor.WorkspaceID, ipID, uploadID))
	if errors.Is(err, pgx.ErrNoRows) {
		return u, nil, nil
	}
	if err != nil {
		return u, nil, err
	}
	if role != "owner" {
		var browse bool
		err = tx.QueryRow(ctx, "SELECT 'browse'=ANY(allowed_purposes) FROM studio_asset_policies WHERE workspace_id=$1 AND ip_id=$2 AND asset_version_id=$3", actor.WorkspaceID, ipID, uploadID).Scan(&browse)
		if err != nil {
			return u, nil, assetAccessError(err)
		}
		if !browse {
			return u, nil, domain.ErrMembershipNotFound
		}
	}
	return u, &v, nil
}

// RegisterAsset serializes retries on the ticket and creates its default policy atomically.
func (s *Store) RegisterAsset(ctx context.Context, actor domain.WorkspaceActor, ipID, uploadID, objectVersion string, rights domain.AssetRights) (domain.AssetVersion, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.AssetVersion{}, err
	}
	defer tx.Rollback(ctx)
	role, err := lockIPAccess(ctx, tx, actor, ipID)
	if err != nil {
		return domain.AssetVersion{}, err
	}
	var valid bool
	err = tx.QueryRow(ctx, `SELECT expires_at>clock_timestamp() FROM studio_asset_uploads WHERE workspace_id=$1 AND ip_id=$2 AND id=$3 AND user_id=$4 FOR UPDATE`, actor.WorkspaceID, ipID, uploadID, actor.UserID).Scan(&valid)
	if err != nil {
		return domain.AssetVersion{}, assetAccessError(err)
	}
	if !valid {
		return domain.AssetVersion{}, application.ErrAssetObject
	}
	v, err := scanAsset(tx.QueryRow(ctx, `INSERT INTO studio_asset_versions AS v(workspace_id,ip_id,id,object_version,title,source,credit,scope,content_type,size_bytes)
	SELECT workspace_id,ip_id,id,$4,title,$5,$6,$7,content_type,size_bytes FROM studio_asset_uploads WHERE workspace_id=$1 AND ip_id=$2 AND id=$3
	ON CONFLICT DO NOTHING RETURNING `+assetColumns, actor.WorkspaceID, ipID, uploadID, objectVersion, rights.Source, rights.Credit, rights.Scope))
	if errors.Is(err, pgx.ErrNoRows) {
		v, err = scanAsset(tx.QueryRow(ctx, visibleAssetMetadata+" AND v.id=$4", actor.WorkspaceID, ipID, role == "owner", uploadID))
		err = assetAccessError(err)
		if err == nil && v.AssetRights != rights {
			err = application.ErrAssetConflict
		}
	} else if err == nil {
		_, err = tx.Exec(ctx, "INSERT INTO studio_asset_policies(workspace_id,ip_id,asset_version_id) VALUES($1,$2,$3)", actor.WorkspaceID, ipID, uploadID)
	}
	if err != nil {
		return domain.AssetVersion{}, err
	}
	return v, tx.Commit(ctx)
}

const visibleAssetMetadata = "SELECT " + assetColumns + ` FROM studio_asset_versions v JOIN studio_asset_policies p
	ON (p.workspace_id,p.ip_id,p.asset_version_id)=(v.workspace_id,v.ip_id,v.id)
	WHERE v.workspace_id=$1 AND v.ip_id=$2 AND ($3 OR 'browse'=ANY(p.allowed_purposes))`

// ListAssets permits an owner to manage withdrawn entries while hiding them from members.
func (s *Store) ListAssets(ctx context.Context, actor domain.WorkspaceActor, ipID string) ([]domain.AssetVersion, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	role, err := lockIPAccess(ctx, tx, actor, ipID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, visibleAssetMetadata+" ORDER BY v.created_at DESC,v.id", actor.WorkspaceID, ipID, role == "owner")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.AssetVersion, error) { return scanAsset(row) })
}

// GetAsset checks the same visibility as the list.
func (s *Store) GetAsset(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID string) (domain.AssetVersion, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.AssetVersion{}, err
	}
	defer tx.Rollback(ctx)
	role, err := lockIPAccess(ctx, tx, actor, ipID)
	if err != nil {
		return domain.AssetVersion{}, err
	}
	v, err := scanAsset(tx.QueryRow(ctx, visibleAssetMetadata+" AND v.id=$4", actor.WorkspaceID, ipID, role == "owner", versionID))
	return v, assetAccessError(err)
}

// AssetObject authorizes the actual use even when the reader is the project owner.
func (s *Store) AssetObject(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID, purpose string) (domain.AssetObject, error) {
	var ref domain.AssetObject
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ref, err
	}
	defer tx.Rollback(ctx)
	if _, err := lockIPAccess(ctx, tx, actor, ipID); err != nil {
		return ref, err
	}
	err = tx.QueryRow(ctx, `SELECT u.object_key,v.object_version,v.content_type,v.title,v.size_bytes FROM studio_asset_versions v
	JOIN studio_asset_uploads u USING(workspace_id,ip_id,id)
	JOIN studio_asset_policies p ON (p.workspace_id,p.ip_id,p.asset_version_id)=(v.workspace_id,v.ip_id,v.id)
	WHERE v.workspace_id=$1 AND v.ip_id=$2 AND v.id=$3 AND $4=ANY(p.allowed_purposes)`, actor.WorkspaceID, ipID, versionID, purpose).Scan(&ref.Key, &ref.Version, &ref.ContentType, &ref.Title, &ref.Size)
	return ref, assetAccessError(err)
}
