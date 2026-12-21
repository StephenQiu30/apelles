package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	k "github.com/StephenQiu30/apelles/backend/internal/agent/application/knowledge"
	p "github.com/StephenQiu30/apelles/backend/internal/agent/application/provider"
	usage "github.com/StephenQiu30/apelles/backend/internal/agent/application/usage"
	ud "github.com/StephenQiu30/apelles/backend/internal/agent/domain/usage"
)

var (
	ErrQuestionConflict        = errors.New("请求键已用于其他问题")
	ErrQuestionMissing         = errors.New("问答记录不存在")
	ErrQuestionInvalid         = errors.New("问题或请求键无效")
	ErrAgentServiceUnavailable = errors.New("独立智能体服务未启用或不可用")
)

type QuestionRequest struct {
	Question   string `json:"question" binding:"required"`
	RequestKey string `json:"requestKey" binding:"required"`
	WorkID     string `json:"workId,omitempty"`
	PreviousID string `json:"previousId,omitempty"`
}
type KnowledgeClaim struct {
	Text     string        `json:"text" binding:"required"`
	Quote    string        `json:"quote" binding:"required"`
	Citation k.EvidencePin `json:"citation" binding:"required"`
}
type QuestionSummary struct {
	ID        string    `json:"id" binding:"required"`
	Question  string    `json:"question" binding:"required"`
	State     string    `json:"state" binding:"required"`
	Stage     string    `json:"stage" binding:"required"`
	CreatedAt time.Time `json:"createdAt" binding:"required"`
}
type QuestionView struct {
	QuestionSummary
	Claims     []KnowledgeClaim `json:"claims" binding:"required"`
	References []k.EvidencePin  `json:"references" binding:"required"`
	Attempts   []ModelAttempt   `json:"attempts" binding:"required"`
}
type StoredQuestion struct {
	QuestionSummary
	Claims     []KnowledgeClaim
	Pins       []k.EvidencePin
	PreviousID string
}
type EvidenceAccess interface {
	Authorize(context.Context, k.ProductionScope) error
	Search(context.Context, k.ProductionScope, string) (k.EvidenceResult, error)
	Read(context.Context, k.ProductionScope, k.EvidencePin) (k.ProductionEvidence, error)
}
type ModelAttempt struct {
	Ordinal      int    `json:"ordinal"`
	State        string `json:"state"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	PriceVersion string `json:"priceVersion"`
	Estimate     int    `json:"estimateCents"`
	RequestID    string `json:"providerRequestId,omitempty"`
	Input        int    `json:"promptTokens"`
	Output       int    `json:"completionTokens"`
	Cost         int    `json:"costCents"`
}
type QuestionStore interface {
	Register(context.Context, k.ProductionScope, QuestionRequest) (StoredQuestion, bool, error)
	Get(context.Context, k.ProductionScope, string) (StoredQuestion, error)
	List(context.Context, k.ProductionScope) ([]QuestionSummary, error)
	Stage(context.Context, string, string) error
	Finish(context.Context, string, string, string, []KnowledgeClaim, []k.EvidencePin) error
	Cancel(context.Context, string) error
	Interrupted(context.Context) ([]string, error)
	BeginAttempt(context.Context, string, ModelAttempt) error
	CompleteAttempt(context.Context, string, ModelAttempt) error
	Attempts(context.Context, string) ([]ModelAttempt, error)
}

// KnowledgeRunner executes the model/tool loop using only these scoped capabilities.
type KnowledgeRunner interface {
	Execute(context.Context, string, string, func(context.Context, string, json.RawMessage) (any, error)) (string, error)
}

type Questions struct {
	workers         sync.WaitGroup
	closing         bool
	store           QuestionStore
	evidence        EvidenceAccess
	runner          KnowledgeRunner
	models          p.ModelClient
	usage           *usage.Service
	provider, model string
	lifecycle       context.Context
	slots           chan struct{}
	mu              sync.Mutex
	active          map[string]context.CancelFunc
}

func NewQuestions(ctx context.Context, store QuestionStore, evidence EvidenceAccess, runner KnowledgeRunner, models p.ModelClient, budget *usage.Service, provider, model string) *Questions {
	if ctx == nil {
		ctx = context.Background()
	}
	return &Questions{store: store, evidence: evidence, runner: runner, models: models, usage: budget, provider: provider, model: model, lifecycle: ctx, slots: make(chan struct{}, 8), active: make(map[string]context.CancelFunc)}
}

func (q *Questions) Start(ctx context.Context, scope k.ProductionScope, req QuestionRequest) (QuestionSummary, error) {
	req.Question = strings.TrimSpace(req.Question)
	req.RequestKey = strings.TrimSpace(req.RequestKey)
	if req.Question == "" || req.RequestKey == "" || utf8.RuneCountInString(req.Question) > 1024 || len(req.RequestKey) > 128 || len(req.PreviousID) > 64 {
		return QuestionSummary{}, ErrQuestionInvalid
	}
	scope.WorkID = req.WorkID
	if err := q.evidence.Authorize(ctx, scope); err != nil {
		return QuestionSummary{}, err
	}
	if req.PreviousID != "" {
		if _, err := q.store.Get(ctx, scope, req.PreviousID); err != nil {
			return QuestionSummary{}, err
		}
	}
	row, created, err := q.store.Register(ctx, scope, req)
	if err != nil || !created {
		return row.QuestionSummary, err
	}
	runCtx, cancel := context.WithTimeout(q.lifecycle, 90*time.Second)
	q.mu.Lock()
	if q.closing || q.lifecycle.Err() != nil {
		q.mu.Unlock()
		cancel()
		q.finish(row.ID, "interrupted", "shutdown", nil, nil)
		row.State = "interrupted"
		return row.QuestionSummary, nil
	}
	q.active[row.ID] = cancel
	q.workers.Add(1)
	q.mu.Unlock()
	go func() {
		defer q.workers.Done()
		defer func() { cancel(); q.mu.Lock(); delete(q.active, row.ID); q.mu.Unlock() }()
		select {
		case q.slots <- struct{}{}:
			defer func() { <-q.slots }()
		default:
			q.finish(row.ID, "busy", "admission", nil, nil)
			return
		}
		q.run(runCtx, scope, row)
	}()
	return row.QuestionSummary, nil
}

func (q *Questions) List(ctx context.Context, scope k.ProductionScope) ([]QuestionSummary, error) {
	if err := q.evidence.Authorize(ctx, scope); err != nil {
		return nil, err
	}
	return q.store.List(ctx, scope)
}
func (q *Questions) View(ctx context.Context, scope k.ProductionScope, id string) (QuestionView, error) {
	var v QuestionView
	if err := q.evidence.Authorize(ctx, scope); err != nil {
		return v, err
	}
	r, err := q.store.Get(ctx, scope, id)
	if err != nil {
		return v, err
	}
	v.QuestionSummary = r.QuestionSummary
	v.Claims = []KnowledgeClaim{}
	v.References = []k.EvidencePin{}
	for _, c := range r.Claims {
		if !slices.Contains(v.References, c.Citation) {
			v.References = append(v.References, c.Citation)
		}
	}
	v.Attempts, err = q.store.Attempts(ctx, id)
	if err != nil {
		return v, err
	}
	for _, pin := range r.Pins {
		if _, err := q.evidence.Read(ctx, scope, pin); err != nil {
			if !errors.Is(err, k.ErrEvidenceDenied) {
				return v, err
			}
			v.State = "restricted"
			return v, nil
		}
	}
	if len(r.Claims) > 0 {
		v.Claims = r.Claims
	}
	return v, nil
}

func (q *Questions) Cancel(ctx context.Context, scope k.ProductionScope, id string) error {
	if err := q.evidence.Authorize(ctx, scope); err != nil {
		return err
	}
	row, err := q.store.Get(ctx, scope, id)
	if err != nil || row.State != "running" {
		return err
	}
	if err := q.store.Cancel(ctx, id); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if cancel := q.active[id]; cancel != nil {
		cancel()
	}
	return nil
}

// Recover on startup and before accepting work. Expired runs never replay a model request.
func (q *Questions) Recover(ctx context.Context) error {
	ids, err := q.store.Interrupted(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := q.finalize(ctx, id, "interrupted", "runtime", nil, nil); err != nil {
			return err
		}
	}
	return nil
}
func (q *Questions) finish(id, state, stage string, claims []KnowledgeClaim, pins []k.EvidencePin) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := q.finalize(ctx, id, state, stage, claims, pins); err != nil {
		slog.Error("knowledge question finalization failed", "run", id, "stage", stage)
	}
}
func (q *Questions) finalize(ctx context.Context, id, state, stage string, claims []KnowledgeClaim, pins []k.EvidencePin) error {
	attempts, err := q.store.Attempts(ctx, id)
	if err != nil {
		return err
	}
	holdID := ud.KnowledgeReservationPrefix + id
	hold, err := q.usage.GetReservation(holdID)
	if err != nil && !errors.Is(err, ud.ErrReservationNotFound) {
		return err
	}
	if hold != nil && hold.State == ud.StateReserved {
		steps := []ud.SettlementStep{}
		unknown := 0
		for _, a := range attempts {
			switch a.State {
			case "known":
				steps = append(steps, ud.SettlementStep{Step: "llm", Provider: a.Provider, ModelID: a.Model, PriceVersion: a.PriceVersion, PromptTokens: a.Input, CompletionTokens: a.Output, CostCents: a.Cost})
			case "unknown", "sent":
				unknown += a.Estimate
			}
		}
		_, err = q.usage.SettleDetailed(ctx, ud.SettleRequest{ReservationID: holdID, Steps: steps, CountSuccess: state == "answered" || state == "conflict" || state == "insufficient", UnknownCents: unknown, UnknownReason: "knowledge-run " + id})
		if err != nil && !errors.Is(err, ud.ErrInvalidReservation) {
			return err
		}
	}
	return q.store.Finish(ctx, id, state, stage, claims, pins)
}

// Wait drains active knowledge runs and persisted model receipts at shutdown.
func (q *Questions) Wait() {
	q.mu.Lock()
	q.closing = true
	q.mu.Unlock()
	q.workers.Wait()
}

// QuestionAudit is a content-free operational record available to platform administrators.
type QuestionAudit struct {
	ID        string         `json:"id" binding:"required"`
	State     string         `json:"state" binding:"required"`
	Stage     string         `json:"stage" binding:"required"`
	CreatedAt time.Time      `json:"createdAt" binding:"required"`
	Attempts  []ModelAttempt `json:"attempts" binding:"required"`
}
