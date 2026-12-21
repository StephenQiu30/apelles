// Package memory coordinates scoped short-term and long-term Agent memory operations.
package memory

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	dom "github.com/StephenQiu30/apelles/backend/internal/agent/domain/memory"
)

// Store defines the persistence boundary for Agent memories and session checkpoints.
type Store interface {
	SaveMemory(ctx context.Context, input dom.SaveInput) (dom.Record, error)
	ListActiveMemories(ctx context.Context, workspaceID, userID string, includeWorkspace bool) ([]dom.Record, error)
	TouchMemories(ctx context.Context, ids []string) error
	ForgetMemory(ctx context.Context, workspaceID, userID, memoryID string) error
	RevokeBySource(ctx context.Context, workspaceID string, ref dom.SourceRef) (int64, error)

	AppendTurn(ctx context.Context, turn dom.ShortTermTurn) (dom.ShortTermTurn, error)
	ListRecentTurns(ctx context.Context, workspaceID, userID, sessionID string, limit int) ([]dom.ShortTermTurn, error)
	SaveCheckpoint(ctx context.Context, cp dom.SessionCheckpoint) (dom.SessionCheckpoint, error)
	LatestCheckpoint(ctx context.Context, workspaceID, userID, sessionID string) (*dom.SessionCheckpoint, error)
}

// Service implements scoped memory governance, relevance scoring, and revocation filtering.
type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) Save(ctx context.Context, input dom.SaveInput) (dom.Record, error) {
	if err := input.Validate(); err != nil {
		return dom.Record{}, err
	}
	return s.store.SaveMemory(ctx, input)
}

func (s *Service) Recall(ctx context.Context, input dom.RecallInput) ([]dom.Record, error) {
	input.WorkspaceID = strings.TrimSpace(input.WorkspaceID)
	input.UserID = strings.TrimSpace(input.UserID)
	if input.WorkspaceID == "" || input.UserID == "" {
		return nil, dom.ErrInvalidMemory
	}
	limit := input.Limit
	if limit <= 0 || limit > 32 {
		limit = 8
	}
	records, err := s.store.ListActiveMemories(ctx, input.WorkspaceID, input.UserID, input.IncludeWorkspace)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	queryTokens := tokenize(input.Query)

	type scoredRecord struct {
		record dom.Record
		score  float64
	}
	candidates := make([]scoredRecord, 0, len(records))
	for _, rec := range records {
		if rec.Status != dom.StatusActive {
			continue
		}
		if rec.ExpiresAt != nil && !rec.ExpiresAt.After(now) {
			continue
		}
		if input.Kind != "" && rec.Kind != input.Kind {
			continue
		}
		if dom.ReferencesRevoked(rec.SourceRefs, input.RevokedSourceRefs) {
			continue
		}
		if len(input.Tags) > 0 && !hasAnyTag(rec.Tags, input.Tags) {
			continue
		}
		score := scoreMemory(rec, queryTokens, now)
		if len(queryTokens) > 0 && score <= 0 {
			continue
		}
		candidates = append(candidates, scoredRecord{record: rec, score: score})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].record.UpdatedAt.After(candidates[j].record.UpdatedAt)
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}

	out := make([]dom.Record, 0, len(candidates))
	ids := make([]string, 0, len(candidates))
	for _, item := range candidates {
		out = append(out, item.record)
		ids = append(ids, item.record.ID)
	}
	if len(ids) > 0 {
		_ = s.store.TouchMemories(ctx, ids)
	}
	return out, nil
}

func (s *Service) Forget(ctx context.Context, workspaceID, userID, memoryID string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	memoryID = strings.TrimSpace(memoryID)
	if workspaceID == "" || userID == "" || memoryID == "" {
		return dom.ErrInvalidMemory
	}
	return s.store.ForgetMemory(ctx, workspaceID, userID, memoryID)
}

func (s *Service) RevokeBySource(ctx context.Context, workspaceID string, ref dom.SourceRef) (int64, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	ref.SourceID = strings.TrimSpace(ref.SourceID)
	ref.VersionID = strings.TrimSpace(ref.VersionID)
	if workspaceID == "" || ref.SourceID == "" {
		return 0, dom.ErrInvalidMemory
	}
	return s.store.RevokeBySource(ctx, workspaceID, ref)
}

func (s *Service) AppendTurn(ctx context.Context, turn dom.ShortTermTurn) (dom.ShortTermTurn, error) {
	turn.SessionID = strings.TrimSpace(turn.SessionID)
	turn.WorkspaceID = strings.TrimSpace(turn.WorkspaceID)
	turn.UserID = strings.TrimSpace(turn.UserID)
	if turn.SessionID == "" || turn.WorkspaceID == "" || turn.UserID == "" {
		return dom.ShortTermTurn{}, dom.ErrInvalidMemory
	}
	if turn.Role != "user" && turn.Role != "assistant" {
		return dom.ShortTermTurn{}, dom.ErrInvalidMemory
	}
	if len(turn.Content) > 16384 {
		return dom.ShortTermTurn{}, dom.ErrInvalidMemory
	}
	if turn.SourceRefs == nil {
		turn.SourceRefs = []dom.SourceRef{}
	}
	return s.store.AppendTurn(ctx, turn)
}

func (s *Service) SaveCheckpoint(ctx context.Context, cp dom.SessionCheckpoint) (dom.SessionCheckpoint, error) {
	cp.SessionID = strings.TrimSpace(cp.SessionID)
	cp.WorkspaceID = strings.TrimSpace(cp.WorkspaceID)
	cp.UserID = strings.TrimSpace(cp.UserID)
	cp.Summary = strings.TrimSpace(cp.Summary)
	if cp.SessionID == "" || cp.WorkspaceID == "" || cp.UserID == "" || cp.Summary == "" {
		return dom.SessionCheckpoint{}, dom.ErrInvalidMemory
	}
	if utf8.RuneCountInString(cp.Summary) > 8000 || cp.CoveredMessages < 0 || cp.TokenEstimate < 0 {
		return dom.SessionCheckpoint{}, dom.ErrInvalidMemory
	}
	if cp.ActiveSkills == nil {
		cp.ActiveSkills = []string{}
	}
	if cp.EvidenceRefs == nil {
		cp.EvidenceRefs = []dom.SourceRef{}
	}
	return s.store.SaveCheckpoint(ctx, cp)
}

func (s *Service) GetShortTermContext(
	ctx context.Context,
	workspaceID, userID, sessionID string,
	limit int,
	revoked []dom.SourceRef,
) (dom.ShortTermContext, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	sessionID = strings.TrimSpace(sessionID)
	if workspaceID == "" || userID == "" || sessionID == "" {
		return dom.ShortTermContext{}, dom.ErrInvalidMemory
	}
	if limit <= 0 || limit > 64 {
		limit = 20
	}
	cp, err := s.store.LatestCheckpoint(ctx, workspaceID, userID, sessionID)
	if err != nil {
		return dom.ShortTermContext{}, err
	}
	// Drop any checkpoint whose backing evidence has been revoked.
	if cp != nil && dom.ReferencesRevoked(cp.EvidenceRefs, revoked) {
		cp = nil
	}
	turns, err := s.store.ListRecentTurns(ctx, workspaceID, userID, sessionID, limit)
	if err != nil {
		return dom.ShortTermContext{}, err
	}
	filtered := make([]dom.ShortTermTurn, 0, len(turns))
	for _, turn := range turns {
		if dom.ReferencesRevoked(turn.SourceRefs, revoked) {
			continue
		}
		filtered = append(filtered, turn)
	}
	return dom.ShortTermContext{
		SessionID:  sessionID,
		Checkpoint: cp,
		Turns:      filtered,
	}, nil
}

func isCJK(r rune) bool {
	return (r >= 0x4e00 && r <= 0x9fff) || (r >= 0x3400 && r <= 0x4dbf)
}

func tokenize(query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	seen := make(map[string]struct{})
	add := func(tok string) {
		if tok != "" {
			seen[tok] = struct{}{}
		}
	}
	var latin []rune
	var cjk []rune
	flushLatin := func() {
		if len(latin) > 0 {
			add(string(latin))
			latin = latin[:0]
		}
	}
	flushCJK := func() {
		if len(cjk) == 0 {
			return
		}
		if len(cjk) <= 2 {
			add(string(cjk))
		} else {
			for i := 0; i < len(cjk)-1; i++ {
				add(string(cjk[i : i+2]))
			}
		}
		cjk = cjk[:0]
	}
	for _, r := range q {
		switch {
		case isCJK(r):
			flushLatin()
			cjk = append(cjk, r)
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			flushCJK()
			latin = append(latin, r)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	tokens := make([]string, 0, len(seen))
	for tok := range seen {
		tokens = append(tokens, tok)
	}
	return tokens
}

func hasAnyTag(have, want []string) bool {
	for _, w := range want {
		wl := strings.ToLower(strings.TrimSpace(w))
		for _, h := range have {
			if strings.ToLower(strings.TrimSpace(h)) == wl {
				return true
			}
		}
	}
	return false
}

func scoreMemory(rec dom.Record, queryTokens []string, now time.Time) float64 {
	ageHours := now.Sub(rec.UpdatedAt).Hours()
	if ageHours < 0 {
		ageHours = 0
	}
	recencyBoost := 1.0 / (1.0 + ageHours/168.0) // Half-life ~7 days.
	importanceWeight := float64(rec.Importance) * 0.4
	if len(queryTokens) == 0 {
		return importanceWeight + recencyBoost
	}
	haystack := strings.ToLower(rec.Summary + " " + strings.Join(rec.Tags, " "))
	hits := 0
	for _, token := range queryTokens {
		if strings.Contains(haystack, token) {
			hits++
		}
	}
	if hits == 0 {
		return 0
	}
	matchRatio := float64(hits) / float64(len(queryTokens))
	return matchRatio*4.0 + importanceWeight + recencyBoost
}
