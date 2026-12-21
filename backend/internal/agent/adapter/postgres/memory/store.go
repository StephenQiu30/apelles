// Package memory persists scoped short-term turns, checkpoints, and long-term memories in PostgreSQL.
package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	dom "github.com/StephenQiu30/apelles/backend/internal/agent/domain/memory"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store implements application/memory.Store backed by PostgreSQL with an optional
// in-memory fallback when Pool is nil (isolated unit tests).
type Store struct {
	pool *pgxpool.Pool

	mu          sync.Mutex
	seq         int64
	memories    map[string]dom.Record
	turns       map[string][]dom.ShortTermTurn
	checkpoints map[string][]dom.SessionCheckpoint
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		pool:        pool,
		memories:    make(map[string]dom.Record),
		turns:       make(map[string][]dom.ShortTermTurn),
		checkpoints: make(map[string][]dom.SessionCheckpoint),
	}
}

func (s *Store) SaveMemory(ctx context.Context, input dom.SaveInput) (dom.Record, error) {
	if s.pool == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.seq++
		now := time.Now().UTC()
		rec := dom.Record{
			ID:          fmt.Sprintf("mem-%d", s.seq),
			WorkspaceID: input.WorkspaceID,
			UserID:      input.UserID,
			Scope:       input.Scope,
			Kind:        input.Kind,
			Summary:     input.Summary,
			Tags:        slices.Clone(input.Tags),
			SourceRunID: input.SourceRunID,
			SourceRefs:  slices.Clone(input.SourceRefs),
			Importance:  input.Importance,
			Status:      dom.StatusActive,
			ExpiresAt:   input.ExpiresAt,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		s.memories[rec.ID] = rec
		return rec, nil
	}

	refsJSON, err := json.Marshal(input.SourceRefs)
	if err != nil {
		return dom.Record{}, err
	}
	var rec dom.Record
	var rawRefs []byte
	err = s.pool.QueryRow(ctx, `
		INSERT INTO agent_memories(workspace_id, user_id, scope, kind, summary, tags, source_run_id, source_refs, importance, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id::text, workspace_id, user_id, scope, kind, summary, tags, source_run_id, source_refs, importance, status, expires_at, last_recalled_at, created_at, updated_at`,
		input.WorkspaceID, input.UserID, input.Scope, input.Kind, input.Summary, input.Tags, input.SourceRunID, refsJSON, input.Importance, input.ExpiresAt,
	).Scan(
		&rec.ID, &rec.WorkspaceID, &rec.UserID, &rec.Scope, &rec.Kind, &rec.Summary,
		&rec.Tags, &rec.SourceRunID, &rawRefs, &rec.Importance, &rec.Status,
		&rec.ExpiresAt, &rec.LastRecalledAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return dom.Record{}, err
	}
	if err := json.Unmarshal(rawRefs, &rec.SourceRefs); err != nil {
		return dom.Record{}, err
	}
	return rec, nil
}

func (s *Store) ListActiveMemories(ctx context.Context, workspaceID, userID string, includeWorkspace bool) ([]dom.Record, error) {
	if s.pool == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := make([]dom.Record, 0, len(s.memories))
		for _, rec := range s.memories {
			if rec.WorkspaceID != workspaceID || rec.Status != dom.StatusActive {
				continue
			}
			if rec.UserID == userID || (includeWorkspace && rec.Scope == dom.ScopeWorkspace) {
				out = append(out, rec)
			}
		}
		return out, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id::text, workspace_id, user_id, scope, kind, summary, tags, source_run_id, source_refs, importance, status, expires_at, last_recalled_at, created_at, updated_at
		FROM agent_memories
		WHERE workspace_id = $1
		  AND status = 'active'
		  AND (expires_at IS NULL OR expires_at > now())
		  AND (user_id = $2 OR ($3 AND scope = 'workspace'))
		ORDER BY importance DESC, updated_at DESC
		LIMIT 200`,
		workspaceID, userID, includeWorkspace,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []dom.Record
	for rows.Next() {
		var rec dom.Record
		var rawRefs []byte
		if err := rows.Scan(
			&rec.ID, &rec.WorkspaceID, &rec.UserID, &rec.Scope, &rec.Kind, &rec.Summary,
			&rec.Tags, &rec.SourceRunID, &rawRefs, &rec.Importance, &rec.Status,
			&rec.ExpiresAt, &rec.LastRecalledAt, &rec.CreatedAt, &rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(rawRefs, &rec.SourceRefs); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) TouchMemories(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if s.pool == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		now := time.Now().UTC()
		for _, id := range ids {
			if rec, ok := s.memories[id]; ok {
				rec.LastRecalledAt = &now
				s.memories[id] = rec
			}
		}
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE agent_memories SET last_recalled_at = now() WHERE id::text = ANY($1)`, ids)
	return err
}

func (s *Store) ForgetMemory(ctx context.Context, workspaceID, userID, memoryID string) error {
	if s.pool == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		rec, ok := s.memories[memoryID]
		if !ok || rec.WorkspaceID != workspaceID || rec.UserID != userID || rec.Status == dom.StatusDeleted {
			return dom.ErrMemoryNotFound
		}
		rec.Status = dom.StatusDeleted
		rec.UpdatedAt = time.Now().UTC()
		s.memories[memoryID] = rec
		return nil
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_memories
		SET status = 'deleted', updated_at = now()
		WHERE id::text = $1 AND workspace_id = $2 AND user_id = $3 AND status <> 'deleted'`,
		memoryID, workspaceID, userID,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return dom.ErrMemoryNotFound
	}
	return nil
}

func (s *Store) RevokeBySource(ctx context.Context, workspaceID string, ref dom.SourceRef) (int64, error) {
	if s.pool == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		var count int64
		now := time.Now().UTC()
		for id, rec := range s.memories {
			if rec.WorkspaceID != workspaceID || rec.Status != dom.StatusActive {
				continue
			}
			if dom.ReferencesRevoked(rec.SourceRefs, []dom.SourceRef{ref}) {
				rec.Status = dom.StatusRevoked
				rec.UpdatedAt = now
				s.memories[id] = rec
				count++
			}
		}
		return count, nil
	}

	var tagRows int64
	if ref.VersionID != "" {
		filterJSON, err := json.Marshal([]dom.SourceRef{ref})
		if err != nil {
			return 0, err
		}
		tag, err := s.pool.Exec(ctx, `
			UPDATE agent_memories
			SET status = 'revoked', updated_at = now()
			WHERE workspace_id = $1 AND status = 'active' AND source_refs @> $2::jsonb`,
			workspaceID, filterJSON,
		)
		if err != nil {
			return 0, err
		}
		tagRows = tag.RowsAffected()
	} else {
		tag, err := s.pool.Exec(ctx, `
			UPDATE agent_memories
			SET status = 'revoked', updated_at = now()
			WHERE workspace_id = $1 AND status = 'active'
			  AND EXISTS (
			    SELECT 1 FROM jsonb_array_elements(source_refs) elem
			    WHERE elem->>'sourceId' = $2
			  )`,
			workspaceID, ref.SourceID,
		)
		if err != nil {
			return 0, err
		}
		tagRows = tag.RowsAffected()
	}
	return tagRows, nil
}

func sessionKey(workspaceID, userID, sessionID string) string {
	return workspaceID + "\x00" + userID + "\x00" + sessionID
}

func (s *Store) AppendTurn(ctx context.Context, turn dom.ShortTermTurn) (dom.ShortTermTurn, error) {
	if s.pool == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		key := sessionKey(turn.WorkspaceID, turn.UserID, turn.SessionID)
		existing := s.turns[key]
		s.seq++
		turn.ID = fmt.Sprintf("turn-%d", s.seq)
		turn.TurnIndex = len(existing) + 1
		turn.CreatedAt = time.Now().UTC()
		turn.SourceRefs = slices.Clone(turn.SourceRefs)
		s.turns[key] = append(existing, turn)
		return turn, nil
	}

	refsJSON, err := json.Marshal(turn.SourceRefs)
	if err != nil {
		return dom.ShortTermTurn{}, err
	}
	var out dom.ShortTermTurn
	var rawRefs []byte
	err = s.pool.QueryRow(ctx, `
		INSERT INTO agent_short_term_turns(session_id, workspace_id, user_id, turn_index, role, content, source_refs)
		VALUES (
			$1, $2, $3,
			COALESCE((SELECT MAX(turn_index) FROM agent_short_term_turns WHERE session_id = $1), 0) + 1,
			$4, $5, $6
		)
		RETURNING id::text, session_id, workspace_id, user_id, turn_index, role, content, source_refs, created_at`,
		turn.SessionID, turn.WorkspaceID, turn.UserID, turn.Role, turn.Content, refsJSON,
	).Scan(
		&out.ID, &out.SessionID, &out.WorkspaceID, &out.UserID,
		&out.TurnIndex, &out.Role, &out.Content, &rawRefs, &out.CreatedAt,
	)
	if err != nil {
		return dom.ShortTermTurn{}, err
	}
	if err := json.Unmarshal(rawRefs, &out.SourceRefs); err != nil {
		return dom.ShortTermTurn{}, err
	}
	return out, nil
}

func (s *Store) ListRecentTurns(ctx context.Context, workspaceID, userID, sessionID string, limit int) ([]dom.ShortTermTurn, error) {
	if s.pool == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		existing := s.turns[sessionKey(workspaceID, userID, sessionID)]
		if len(existing) == 0 {
			return []dom.ShortTermTurn{}, nil
		}
		start := 0
		if len(existing) > limit {
			start = len(existing) - limit
		}
		return slices.Clone(existing[start:]), nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id::text, session_id, workspace_id, user_id, turn_index, role, content, source_refs, created_at
		FROM (
			SELECT id, session_id, workspace_id, user_id, turn_index, role, content, source_refs, created_at
			FROM agent_short_term_turns
			WHERE workspace_id = $1 AND user_id = $2 AND session_id = $3
			ORDER BY turn_index DESC
			LIMIT $4
		) recent
		ORDER BY turn_index ASC`,
		workspaceID, userID, sessionID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []dom.ShortTermTurn{}
	for rows.Next() {
		var turn dom.ShortTermTurn
		var rawRefs []byte
		if err := rows.Scan(
			&turn.ID, &turn.SessionID, &turn.WorkspaceID, &turn.UserID,
			&turn.TurnIndex, &turn.Role, &turn.Content, &rawRefs, &turn.CreatedAt,
		); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(rawRefs, &turn.SourceRefs); err != nil {
			return nil, err
		}
		out = append(out, turn)
	}
	return out, rows.Err()
}

func (s *Store) SaveCheckpoint(ctx context.Context, cp dom.SessionCheckpoint) (dom.SessionCheckpoint, error) {
	if s.pool == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		key := sessionKey(cp.WorkspaceID, cp.UserID, cp.SessionID)
		existing := s.checkpoints[key]
		s.seq++
		cp.ID = fmt.Sprintf("ckpt-%d", s.seq)
		cp.Sequence = len(existing) + 1
		cp.CreatedAt = time.Now().UTC()
		cp.ActiveSkills = slices.Clone(cp.ActiveSkills)
		cp.EvidenceRefs = slices.Clone(cp.EvidenceRefs)
		s.checkpoints[key] = append(existing, cp)
		return cp, nil
	}

	refsJSON, err := json.Marshal(cp.EvidenceRefs)
	if err != nil {
		return dom.SessionCheckpoint{}, err
	}
	var out dom.SessionCheckpoint
	var rawRefs []byte
	err = s.pool.QueryRow(ctx, `
		INSERT INTO agent_session_checkpoints(session_id, workspace_id, user_id, sequence, summary, active_skills, evidence_refs, covered_messages, token_estimate)
		VALUES (
			$1, $2, $3,
			COALESCE((SELECT MAX(sequence) FROM agent_session_checkpoints WHERE session_id = $1), 0) + 1,
			$4, $5, $6, $7, $8
		)
		RETURNING id::text, session_id, workspace_id, user_id, sequence, summary, active_skills, evidence_refs, covered_messages, token_estimate, created_at`,
		cp.SessionID, cp.WorkspaceID, cp.UserID, cp.Summary, cp.ActiveSkills, refsJSON, cp.CoveredMessages, cp.TokenEstimate,
	).Scan(
		&out.ID, &out.SessionID, &out.WorkspaceID, &out.UserID, &out.Sequence,
		&out.Summary, &out.ActiveSkills, &rawRefs, &out.CoveredMessages, &out.TokenEstimate, &out.CreatedAt,
	)
	if err != nil {
		return dom.SessionCheckpoint{}, err
	}
	if err := json.Unmarshal(rawRefs, &out.EvidenceRefs); err != nil {
		return dom.SessionCheckpoint{}, err
	}
	return out, nil
}

func (s *Store) LatestCheckpoint(ctx context.Context, workspaceID, userID, sessionID string) (*dom.SessionCheckpoint, error) {
	if s.pool == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		existing := s.checkpoints[sessionKey(workspaceID, userID, sessionID)]
		if len(existing) == 0 {
			return nil, nil
		}
		latest := existing[len(existing)-1]
		return &latest, nil
	}

	var cp dom.SessionCheckpoint
	var rawRefs []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, session_id, workspace_id, user_id, sequence, summary, active_skills, evidence_refs, covered_messages, token_estimate, created_at
		FROM agent_session_checkpoints
		WHERE workspace_id = $1 AND user_id = $2 AND session_id = $3
		ORDER BY sequence DESC
		LIMIT 1`,
		workspaceID, userID, sessionID,
	).Scan(
		&cp.ID, &cp.SessionID, &cp.WorkspaceID, &cp.UserID, &cp.Sequence,
		&cp.Summary, &cp.ActiveSkills, &rawRefs, &cp.CoveredMessages, &cp.TokenEstimate, &cp.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rawRefs, &cp.EvidenceRefs); err != nil {
		return nil, err
	}
	return &cp, nil
}
