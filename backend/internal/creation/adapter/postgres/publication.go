package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/jackc/pgx/v5"
)

func lockPublisherWork(ctx context.Context, tx pgx.Tx, actor domain.WorkspaceActor, ip, work string) error {
	var id string
	return workError(tx.QueryRow(ctx, "SELECT id FROM studio_works WHERE workspace_id=$1 AND ip_id=$2 AND id=$3 FOR UPDATE", actor.WorkspaceID, ip, work).Scan(&id))
}

const eventColumns = "id, previous_id, release_id, action, reason, actor_id, created_at"

// readPublication recovers the last recorded state even after its public links are disabled.
func readPublication(ctx context.Context, tx pgx.Tx, work string, withHistory bool) (domain.PublicationState, error) {
	state := domain.PublicationState{Status: "unpublished", History: []domain.ReleaseEvent{}}
	query := "SELECT " + eventColumns + " FROM studio_release_events WHERE work_id=$1 ORDER BY sequence DESC"
	if !withHistory {
		query += " LIMIT 1"
	}
	rows, err := tx.Query(ctx, query, work)
	if err != nil {
		return state, err
	}
	state.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[domain.ReleaseEvent])
	if err != nil {
		return state, err
	}
	// Snapshots created before publication events retain their own ID as the predecessor.
	if len(state.History) > 0 {
		event := state.History[0]
		state.HeadID = event.ID
		state.ReleaseID = event.ReleaseID
	}
	var active bool
	err = tx.QueryRow(ctx, `SELECT id,render_id,intro,breakdown,remix_rules,public_ip_name,public_characters,public_world,active FROM studio_releases WHERE work_id=$1 AND ($2='' OR id=$2) ORDER BY published_at DESC,id DESC LIMIT 1`, work, state.ReleaseID).Scan(&state.ReleaseID, &state.RenderID, &state.Copy.Intro, &state.Copy.Breakdown, &state.Copy.RemixRules, &state.Copy.IPName, &state.Copy.Characters, &state.Copy.World, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if state.HeadID == "" {
		state.HeadID = state.ReleaseID
	}
	if !active {
		state.Status = "withdrawn"
		return state, nil
	}
	var live bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 "+liveRelease+" AND w.id=$1 AND l.id=$2)", work, state.ReleaseID).Scan(&live); err != nil {
		return state, err
	}
	state.Status = "blocked"
	if live {
		state.Status = "published"
	}
	return state, nil
}
func (s *Store) PublicationState(ctx context.Context, actor domain.WorkspaceActor, ip, work string) (domain.PublicationState, error) {
	var state domain.PublicationState
	err := s.withIPAccess(ctx, actor, ip, true, func(tx pgx.Tx) error {
		if err := lockPublisherWork(ctx, tx, actor, ip, work); err != nil {
			return err
		}
		var err error
		state, err = readPublication(ctx, tx, work, true)
		return err
	})
	return state, err
}
func publicationInputs(ctx context.Context, tx pgx.Tx, actor domain.WorkspaceActor, ip, work, render string) (string, []string, error) {
	var title string
	var ids []string
	err := tx.QueryRow(ctx, `SELECT w.title,r.asset_ids FROM studio_works w JOIN studio_renders r ON r.work_id=w.id
 WHERE w.workspace_id=$1 AND w.ip_id=$2 AND w.id=$3 AND r.id=$4 AND w.current_board_id=r.board_id AND r.status='ready'`, actor.WorkspaceID, ip, work, render).Scan(&title, &ids)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, domain.ErrPublicationRender
	}
	if err != nil {
		return "", nil, err
	}
	_, err = renderAssets(ctx, tx, actor.WorkspaceID, ip, ids, []string{"publish", "public_browse", "production"})
	if errors.Is(err, domain.ErrDeliveryNotReady) {
		return "", nil, domain.ErrPublicationRights
	}
	return title, ids, err
}
func (s *Store) PreviewRelease(ctx context.Context, actor domain.WorkspaceActor, ip, work, render string, copy domain.ReleaseCopy) (domain.Release, error) {
	var release domain.Release
	copy = normalizeReleaseCopy(copy)
	if !validCopy(copy) {
		return release, domain.ErrWorkInput
	}
	err := s.withIPAccess(ctx, actor, ip, true, func(tx pgx.Tx) error {
		if err := lockPublisherWork(ctx, tx, actor, ip, work); err != nil {
			return err
		}
		if _, _, err := publicationInputs(ctx, tx, actor, ip, work, render); err != nil {
			return err
		}
		// Reuse the public projection against the selected render with the proposed text.
		var err error
		release, err = readRelease(tx.QueryRow(ctx, "SELECT "+releaseFields+` FROM studio_works w JOIN studio_renders r ON r.work_id=w.id
 JOIN studio_storyboard_versions b ON (b.work_id,b.id)=(w.id,r.board_id)
 `+projectPublicID+` CROSS JOIN LATERAL (SELECT ''::text AS id,$3::text AS intro,$4::text AS breakdown,w.title,$5::text AS public_ip_name,$6::text AS public_characters,$7::text AS public_world) l WHERE w.id=$1 AND r.id=$2`, work, render, copy.Intro, copy.Breakdown, copy.IPName, copy.Characters, copy.World))
		return err
	})
	return release, err
}
func (s *Store) Publish(ctx context.Context, actor domain.WorkspaceActor, ip, work, render, expected string, copy domain.ReleaseCopy) (string, error) {
	var result string
	copy = normalizeReleaseCopy(copy)
	if !validCopy(copy) {
		return "", domain.ErrWorkInput
	}
	err := s.withIPAccess(ctx, actor, ip, true, func(tx pgx.Tx) error {
		if err := lockPublisherWork(ctx, tx, actor, ip, work); err != nil {
			return err
		}
		state, err := readPublication(ctx, tx, work, false)
		if err != nil {
			return err
		}
		equivalent := state.Status == "published" && state.RenderID == render && state.Copy == copy
		if state.HeadID != expected {
			if equivalent && len(state.History) > 0 && state.History[0].PreviousID == expected && state.History[0].ActorID == actor.UserID {
				result = state.ReleaseID
				return nil
			}
			return domain.ErrWorkConflict
		}
		title, _, err := publicationInputs(ctx, tx, actor, ip, work, render)
		if err != nil {
			return err
		}
		if equivalent {
			result = state.ReleaseID
			return nil
		}
		if _, err = tx.Exec(ctx, "UPDATE studio_releases SET active=false WHERE work_id=$1 AND active", work); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO studio_releases(work_id,render_id,title,intro,breakdown,publisher_id,remix_rules,public_ip_name,public_characters,public_world,withdrawal_cursor) VALUES ($1,$2,$3,$4,$5,$6,$7,$9,$10,$11,(SELECT coalesce(max(withdrawal_cursor),0) FROM studio_asset_policy_audit WHERE workspace_id=$8)) RETURNING id`, work, render, title, copy.Intro, copy.Breakdown, actor.UserID, copy.RemixRules, actor.WorkspaceID, copy.IPName, copy.Characters, copy.World).Scan(&result)
		if err != nil {
			return err
		}
		action := "publish"
		if state.Status == "published" || state.Status == "blocked" {
			action = "update"
		}
		_, err = tx.Exec(ctx, `INSERT INTO studio_release_events(id,work_id,previous_id,release_id,action,actor_id) VALUES($1,$2,$3,$1,$4,$5)`, result, work, expected, action, actor.UserID)
		return err
	})
	return result, err
}
func normalizeReleaseCopy(copy domain.ReleaseCopy) domain.ReleaseCopy {
	copy.Intro = strings.TrimSpace(copy.Intro)
	copy.Breakdown = strings.TrimSpace(copy.Breakdown)
	copy.RemixRules = strings.TrimSpace(copy.RemixRules)
	copy.IPName = strings.TrimSpace(copy.IPName)
	copy.Characters = strings.TrimSpace(copy.Characters)
	copy.World = strings.TrimSpace(copy.World)
	return copy
}
func validCopy(copy domain.ReleaseCopy) bool {
	return copy.Intro != "" && copy.Breakdown != "" && len([]rune(copy.Intro)) <= 2000 && len([]rune(copy.Breakdown)) <= 8000 && len([]rune(copy.RemixRules)) <= 2000 && len([]rune(copy.IPName)) <= 120 && len([]rune(copy.Characters)) <= 2000 && len([]rune(copy.World)) <= 2000
}
func (s *Store) WithdrawRelease(ctx context.Context, actor domain.WorkspaceActor, ip, work, expected, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 1000 {
		return domain.ErrWorkInput
	}
	return s.withIPAccess(ctx, actor, ip, true, func(tx pgx.Tx) error {
		if err := lockPublisherWork(ctx, tx, actor, ip, work); err != nil {
			return err
		}
		state, err := readPublication(ctx, tx, work, false)
		if err != nil {
			return err
		}
		if len(state.History) > 0 {
			last := state.History[0]
			if last.Action == "withdraw" && last.PreviousID == expected && last.Reason == reason && last.ActorID == actor.UserID {
				return nil
			}
		}
		if state.HeadID != expected || state.Status == "withdrawn" || state.Status == "unpublished" {
			return domain.ErrWorkConflict
		}
		if _, err = tx.Exec(ctx, "UPDATE studio_releases SET active=false WHERE work_id=$1 AND id=$2", work, state.ReleaseID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO studio_release_events(work_id,previous_id,release_id,action,reason,actor_id) VALUES($1,$2,$3,'withdraw',$4,$5)`, work, expected, state.ReleaseID, reason, actor.UserID)
		return err
	})
}
