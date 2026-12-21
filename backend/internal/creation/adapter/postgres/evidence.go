package postgres

import (
	"context"
	"errors"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

const sourceFields = "source_id,version_id,title,kind,current,purposes"
const sourceProject = " FROM studio_evidence_sources WHERE workspace_id=$1 AND ip_id=$2"

// PublishedEvidenceScope derives the tenant from a currently accessible work.
func (s *Store) PublishedEvidenceScope(ctx context.Context, work, user, purpose string) (domain.EvidenceScope, error) {
	scope := domain.EvidenceScope{WorkID: work, UserID: user, Purpose: purpose}
	if work == "" || purpose != "public_browse" && (purpose != "remix" || user == "") {
		return scope, domain.ErrMembershipNotFound
	}
	err := s.pool.QueryRow(ctx, "SELECT w.workspace_id,w.ip_id"+liveRelease+" AND w.id=$1 AND ($2='public_browse' OR l.remix_rules!='')", work, purpose).Scan(&scope.WorkspaceID, &scope.IPID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrMembershipNotFound
	}
	return scope, err
}

func releaseScope(scope domain.EvidenceScope) bool {
	return scope.WorkID != "" && (scope.Purpose == "public_browse" || scope.Purpose == "remix")
}

func (s *Store) withEvidenceAccess(ctx context.Context, scope domain.EvidenceScope, owner bool, perform func(pgx.Tx) error) error {
	if owner || !releaseScope(scope) {
		return s.withIPAccess(ctx, domain.WorkspaceActor{WorkspaceID: scope.WorkspaceID, UserID: scope.UserID}, scope.IPID, owner, perform)
	}
	if scope.Purpose == "remix" && scope.UserID == "" {
		return domain.ErrMembershipNotFound
	}
	// The rights check and the source projection must observe the same release and asset policies.
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var live bool
		err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 "+liveRelease+" AND w.id=$1 AND w.workspace_id=$2 AND w.ip_id=$3 AND ($4='public_browse' OR l.remix_rules!=''))", scope.WorkID, scope.WorkspaceID, scope.IPID, scope.Purpose).Scan(&live)
		if err != nil {
			return err
		}
		if !live {
			return domain.ErrMembershipNotFound
		}
		return perform(tx)
	})
}

func (s *Store) AuthorizeEvidence(ctx context.Context, scope domain.EvidenceScope) error {
	if releaseScope(scope) {
		resolved, err := s.PublishedEvidenceScope(ctx, scope.WorkID, scope.UserID, scope.Purpose)
		if err != nil {
			return err
		}
		if scope.WorkspaceID != resolved.WorkspaceID || scope.IPID != resolved.IPID {
			return domain.ErrMembershipNotFound
		}
		return nil
	}
	_, err := s.Get(ctx, domain.WorkspaceActor{WorkspaceID: scope.WorkspaceID, UserID: scope.UserID}, scope.IPID)
	if err != nil || scope.WorkID == "" {
		return err
	}
	var exists bool
	err = s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM studio_works WHERE workspace_id=$1 AND ip_id=$2 AND id=$3)", scope.WorkspaceID, scope.IPID, scope.WorkID).Scan(&exists)
	if err == nil && !exists {
		return domain.ErrMembershipNotFound
	}
	return err
}

// EvidenceVersions reads metadata under a live IP grant. Only owners can see inactive text grants.
func (s *Store) EvidenceVersions(ctx context.Context, scope domain.EvidenceScope, manage bool) ([]domain.SourceVersion, error) {
	var refs []domain.SourceVersion
	err := s.withEvidenceAccess(ctx, scope, manage, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT "+sourceFields+sourceProject+" AND ($3 OR $4=ANY(purposes)) ORDER BY title,current DESC,version_id", scope.WorkspaceID, scope.IPID, manage, scope.Purpose)
		if err != nil {
			return err
		}
		refs, err = pgx.CollectRows(rows, pgx.RowToStructByPos[domain.SourceVersion])
		return err
	})
	return refs, err
}

func (s *Store) ReadEvidenceSource(ctx context.Context, scope domain.EvidenceScope, sourceID, versionID string) (domain.EvidenceSource, error) {
	var ref domain.EvidenceSource
	err := s.withEvidenceAccess(ctx, scope, false, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "SELECT "+sourceFields+",content"+sourceProject+
			" AND source_id=$3 AND version_id=$4 AND $5=ANY(purposes) AND ($6='' OR EXISTS(SELECT 1 FROM studio_works w WHERE w.workspace_id=$1 AND w.ip_id=$2 AND w.id=$6))",
			scope.WorkspaceID, scope.IPID, sourceID, versionID, scope.Purpose, scope.WorkID).Scan(&ref.SourceID, &ref.SourceVersionID, &ref.Title, &ref.Kind, &ref.Current, &ref.Purposes, &ref.Content)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrMembershipNotFound
		}
		return err
	})
	return ref, err
}

// SetEvidencePurpose changes a single purpose, preserving concurrent decisions for other purposes.
func (s *Store) SetEvidencePurpose(ctx context.Context, scope domain.EvidenceScope, src, ver, purpose string, grant bool) error {
	return s.withIPAccess(ctx, domain.WorkspaceActor{WorkspaceID: scope.WorkspaceID, UserID: scope.UserID}, scope.IPID, true, func(tx pgx.Tx) error {
		var initial []string
		err := tx.QueryRow(ctx, "SELECT initial_purposes"+sourceProject+" AND source_id=$3 AND version_id=$4 AND kind!='asset'", scope.WorkspaceID, scope.IPID, src, ver).Scan(&initial)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrMembershipNotFound
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO studio_text_permissions(workspace_id,ip_id,source_id,source_version_id,purposes)
VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, scope.WorkspaceID, scope.IPID, src, ver, initial)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE studio_text_permissions SET purposes=CASE WHEN NOT $6 THEN array_remove(purposes,$5)
WHEN $5=ANY(purposes) THEN purposes ELSE array_append(purposes,$5) END WHERE workspace_id=$1 AND ip_id=$2 AND source_id=$3 AND source_version_id=$4`, scope.WorkspaceID, scope.IPID, src, ver, purpose, grant)
		return err
	})
}

// IndexSource is reserved for the internal index worker. It cannot read ungranted text.
func (s *Store) IndexSource(ctx context.Context, ws, ip, src, ver string) (string, string, error) {
	var title, body string
	err := s.pool.QueryRow(ctx, "SELECT title,content"+sourceProject+" AND source_id=$3 AND version_id=$4 AND cardinality(purposes)>0", ws, ip, src, ver).Scan(&title, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrMembershipNotFound
	}
	return title, body, err
}

func (s *Store) IndexManifest(ctx context.Context) ([]domain.IndexVersion, error) {
	rows, err := s.pool.Query(ctx, `SELECT workspace_id,ip_id,source_id,version_id FROM studio_evidence_sources WHERE cardinality(purposes)>0`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.IndexVersion])
}
