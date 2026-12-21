package postgres

import (
	"context"
	"errors"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

// Each public projection rechecks every pinned asset. Withdrawals also invalidate an old
// release after a later regrant, until its publisher explicitly reviews a fresh snapshot.
const projectPublicID = ` JOIN studio_ips i ON (i.workspace_id,i.id)=(w.workspace_id,w.ip_id) `

const liveRelease = ` FROM studio_releases l JOIN studio_works w ON w.id=l.work_id JOIN studio_renders r ON r.id=l.render_id
 JOIN studio_storyboard_versions b ON b.work_id=w.id AND b.id=r.board_id
 ` + projectPublicID + ` WHERE l.active AND r.status='ready' AND NOT EXISTS (
 SELECT FROM unnest(r.asset_ids) a(id) WHERE NOT EXISTS (
 SELECT FROM studio_asset_policies p WHERE p.workspace_id=w.workspace_id AND p.ip_id=w.ip_id AND p.asset_version_id=a.id
 AND p.allowed_purposes @> ARRAY['public_browse','publish']))
 AND NOT EXISTS (SELECT FROM studio_asset_policy_audit e WHERE e.workspace_id=w.workspace_id AND e.ip_id=w.ip_id AND e.asset_version_id=ANY(r.asset_ids)
 AND e.decision='withdraw' AND e.purpose IN ('public_browse','publish') AND e.withdrawal_cursor>l.withdrawal_cursor)`

const releaseFields = `w.id,l.id,l.title,l.intro,l.breakdown,i.public_id,l.public_ip_name,l.public_characters,l.public_world,ARRAY(SELECT x->>'subtitle' FROM jsonb_array_elements(b.shots) x),
 (SELECT COALESCE(jsonb_agg(item ORDER BY item->>'credit', item->>'scope'),'[]'::jsonb) FROM
 (SELECT DISTINCT jsonb_build_object('credit',v.credit,'scope',v.scope) AS item FROM studio_asset_versions v
 WHERE v.workspace_id=w.workspace_id AND v.ip_id=w.ip_id AND v.id=ANY(r.asset_ids)) credits)`

func readRelease(row pgx.Row) (domain.Release, error) {
	var p domain.Release
	err := row.Scan(&p.WorkID, &p.Version, &p.Title, &p.Intro, &p.Breakdown, &p.PublicIPID, &p.IPName, &p.Characters, &p.World, &p.Transcript, &p.Credits)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrReleaseNotFound
	}
	return p, err
}
func (s *Store) PublicWorks(ctx context.Context) ([]domain.Release, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+releaseFields+liveRelease+" ORDER BY l.published_at DESC LIMIT 24")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Release, error) { return readRelease(r) })
}
func (s *Store) PublicWork(ctx context.Context, id string) (domain.Release, error) {
	return readRelease(s.pool.QueryRow(ctx, "SELECT "+releaseFields+liveRelease+" AND w.id=$1", id))
}
func (s *Store) PublicArtifact(ctx context.Context, id, version string) (domain.AssetObject, error) {
	var o domain.AssetObject
	err := s.pool.QueryRow(ctx, "SELECT r.object_key,r.object_version,r.size_bytes"+liveRelease+" AND w.id=$1 AND l.id=$2", id, version).Scan(&o.Key, &o.Version, &o.Size)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrReleaseNotFound
	}
	return o, err
}

func (s *Store) PublicIP(ctx context.Context, id string) (domain.PublicIP, error) {
	rows, err := s.pool.Query(ctx, "SELECT w.id,l.title,l.intro,l.public_ip_name,l.public_characters,l.public_world"+liveRelease+" AND i.public_id=$1 ORDER BY l.published_at DESC,l.id DESC", id)
	if err != nil {
		return domain.PublicIP{}, err
	}
	works, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.PublicIPWork, error) {
		var w domain.PublicIPWork
		err := r.Scan(&w.WorkID, &w.Title, &w.Intro, &w.IPName, &w.Characters, &w.World)
		return w, err
	})
	if err != nil {
		return domain.PublicIP{}, err
	}
	if len(works) == 0 {
		return domain.PublicIP{}, domain.ErrReleaseNotFound
	}
	ip := domain.PublicIP{Works: works}
	for _, w := range works {
		if w.IPName != "" {
			ip.Name = w.IPName
			break
		}
	}
	return ip, nil
}
