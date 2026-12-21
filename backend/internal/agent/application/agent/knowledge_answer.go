package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	k "github.com/StephenQiu30/apelles/backend/internal/agent/application/knowledge"
	model "github.com/StephenQiu30/apelles/backend/internal/agent/domain/provider"
	ud "github.com/StephenQiu30/apelles/backend/internal/agent/domain/usage"
)

const (
	receiptTimeout = 5 * time.Second
	questionTurns  = 4
	questionInput  = 4000
	questionOutput = 700
)

var (
	errInvalidAnswer = errors.New("invalid answer")
	errIndexPending  = errors.New("index not ready")
	errIndexFailed   = errors.New("index search failed")
	errUnknownCharge = errors.New("provider outcome unknown")
	errBudget        = errors.New("budget unavailable")
	errTurnLimit     = errors.New("model call limit")
)

type questionLoop struct {
	questions  *Questions
	scope      k.ProductionScope
	id         string
	model      model.ModelInfo
	perAttempt int
	turns      int
	turnLimit  int
	searched   bool
	conflict   bool
	candidates map[string]k.EvidencePin
	read       map[string]k.ProductionEvidence
	pins       []k.EvidencePin
}

func (q *Questions) run(ctx context.Context, scope k.ProductionScope, row StoredQuestion) {
	info, err := q.models.ValidateModelForCall(q.provider, q.model)
	if err != nil {
		q.finish(row.ID, "model_unavailable", "configuration", nil, nil)
		return
	}
	estimate, err := q.usage.EstimateAnswerReserveCents(min(questionInput, info.MaxInputTokens), min(questionOutput, info.MaxOutputTokens), info.PromptPricePerK, info.CompletionPricePerK, 0, 0)
	turnLimit := 0
	if err == nil {
		turnLimit = min(questionTurns, q.usage.GetConfig().MaxSingleReserveCents/estimate)
		if turnLimit == 0 {
			err = ud.ErrSingleRequestBudgetExceeded
		} else {
			_, err = q.usage.ReserveNamed(ctx, ud.KnowledgeReservationPrefix+row.ID, scope.UserID, ud.PurposeAgentChat, estimate*turnLimit)
		}
	}
	if err != nil {
		q.finish(row.ID, "budget_denied", "admission", nil, nil)
		return
	}
	loop := questionLoop{questions: q, scope: scope, id: row.ID, model: info, perAttempt: estimate, turnLimit: turnLimit, candidates: map[string]k.EvidencePin{}, read: map[string]k.ProductionEvidence{}}
	prompt := row.Question
	if row.PreviousID != "" {
		prev, e := q.store.Get(ctx, scope, row.PreviousID)
		if e != nil {
			q.finish(row.ID, "restricted", "history", nil, nil)
			return
		}
		// Previous claims enter the model only while every supporting version remains current.
		if prev.State == "answered" && loop.checkPins(ctx, prev.Pins) == nil {
			history, _ := json.Marshal(prev.Claims)
			prompt = "前次问题：" + prev.Question + "\n已核验的前次回答：" + string(history) + "\n本次问题：" + row.Question
			loop.pins = slices.Clone(prev.Pins)
		}
	}
	answer, err := q.runner.Execute(ctx, row.ID, prompt, loop.bridge)
	state, stage := "failed", "runtime"
	var claims []KnowledgeClaim
	if err == nil {
		stage = "verification"
		claims, err = loop.verify(ctx, answer)
		if err == nil {
			state = "answered"
			if len(claims) == 0 {
				state = "insufficient"
			}
			if loop.conflict && state == "answered" {
				state = "conflict"
			}
			stage = "complete"
		}
	}
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		state = "cancelled"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		state = "timeout"
	case errors.Is(err, k.ErrEvidenceDenied):
		state = "restricted"
		stage = "authorization"
	case errors.Is(err, errIndexPending):
		state = "index_pending"
		stage = "search"
	case errors.Is(err, errIndexFailed), errors.Is(err, k.ErrEvidenceUnavailable):
		state = "index_failed"
		stage = "search"
	case errors.Is(err, errUnknownCharge):
		state = "usage_pending"
		stage = "model"
	case errors.Is(err, errInvalidAnswer):
		state = "invalid_answer"
		stage = "verification"
	case errors.Is(err, ErrAgentServiceUnavailable):
		state = "agent_unavailable"
		stage = "runtime"
	case errors.Is(err, model.ErrProviderNotConfigured):
		state = "model_unavailable"
		stage = "configuration"
	case errors.Is(err, errTurnLimit), errors.Is(err, errBudget):
		state = "budget_denied"
		stage = "model"
	}
	if err != nil || ctx.Err() != nil {
		claims = nil
	}
	q.finish(row.ID, state, stage, claims, loop.pins)
}
func (l *questionLoop) checkPins(ctx context.Context, pins []k.EvidencePin) error {
	if err := l.questions.evidence.Authorize(ctx, l.scope); err != nil {
		return err
	}
	for _, p := range pins {
		e, err := l.questions.evidence.Read(ctx, l.scope, p)
		if err != nil {
			return err
		}
		if !e.Current {
			return k.ErrEvidenceDenied
		}
	}
	return nil
}
func (l *questionLoop) bridge(ctx context.Context, kind string, payload json.RawMessage) (any, error) {
	if err := l.questions.store.Stage(ctx, l.id, kind); err != nil {
		return nil, err
	}
	switch kind {
	case "search":
		var args struct {
			Query string `json:"query"`
		}
		if err := json.Unmarshal(payload, &args); err != nil {
			return nil, err
		}
		res, err := l.questions.evidence.Search(ctx, l.scope, args.Query)
		if err != nil {
			return nil, err
		}
		switch res.State {
		case "not_ready":
			return nil, errIndexPending
		case "failed":
			return nil, errIndexFailed
		case "no_match", "ready", "conflict":
		default:
			return nil, errIndexFailed
		}
		l.searched = true
		l.conflict = l.conflict || res.State == "conflict"
		refs := []string{}
		// Search supplies only ranked opaque handles. Text can enter the prompt only via read.
		for _, e := range res.Evidence[:min(6, len(res.Evidence))] {
			if !e.Current {
				continue
			}
			ref := fmt.Sprintf("s%d", len(l.candidates)+1)
			l.candidates[ref] = e.EvidencePin
			refs = append(refs, ref)
		}
		return struct {
			State      string   `json:"state"`
			References []string `json:"references"`
		}{res.State, refs}, nil
	case "read":
		var args struct {
			Ref string `json:"ref"`
		}
		if err := json.Unmarshal(payload, &args); err != nil {
			return nil, err
		}
		pin, ok := l.candidates[args.Ref]
		if !ok {
			return nil, k.ErrEvidenceDenied
		}
		e, err := l.questions.evidence.Read(ctx, l.scope, pin)
		if err != nil {
			return nil, err
		}
		if !e.Current {
			return nil, k.ErrEvidenceDenied
		}
		l.read[args.Ref] = e
		if !slices.Contains(l.pins, pin) {
			l.pins = append(l.pins, pin)
		}
		return struct {
			Ref     string `json:"ref"`
			Excerpt string `json:"excerpt"`
		}{args.Ref, e.Excerpt}, nil
	case "model":
		return l.call(ctx, payload)
	}
	return nil, errInvalidAnswer
}
func (l *questionLoop) call(ctx context.Context, payload json.RawMessage) (any, error) {
	if l.turns >= l.turnLimit {
		return nil, errTurnLimit
	}
	var req model.GenerateRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return nil, err
	}
	if len(req.Tools) != 2 || req.Tools[0].Function.Name != "search" || req.Tools[1].Function.Name != "read" {
		return nil, errInvalidAnswer
	}
	// Counting bytes is a conservative upper bound on text tokens including framing.
	if len(payload) > min(l.model.MaxInputTokens, questionInput) {
		return nil, errBudget
	}
	if current, err := l.questions.models.ValidateModelForCall(l.model.ProviderID, l.model.ModelID); err != nil || current.PriceVersion != l.model.PriceVersion || current.PromptPricePerK != l.model.PromptPricePerK || current.CompletionPricePerK != l.model.CompletionPricePerK {
		return nil, errBudget
	}
	if err := l.checkPins(ctx, l.pins); err != nil {
		return nil, err
	}
	req.ModelID = l.model.ModelID
	req.ProviderID = l.model.ProviderID
	req.MaxTokens = min(questionOutput, l.model.MaxOutputTokens)
	l.turns++
	a := ModelAttempt{Ordinal: l.turns, State: "sent", Provider: req.ProviderID, Model: req.ModelID, PriceVersion: l.model.PriceVersion, Estimate: l.perAttempt}
	if err := l.questions.store.BeginAttempt(ctx, l.id, a); err != nil {
		return nil, err
	}
	result, callErr := l.questions.models.Generate(ctx, &req)
	a.State = "unknown"
	if result != nil {
		a.RequestID = result.ProviderRequestID
		if !result.UsageMissing {
			a.State = "known"
			a.Input = result.PromptTokens
			a.Output = result.CompletionTokens
			a.Cost = result.CostCents
			if result.Simulated {
				a.State = "simulated"
				a.Cost = 0
			}
		}
	}
	if errors.Is(callErr, model.ErrProviderNotConfigured) || errors.Is(callErr, model.ErrModelNotAllowed) || errors.Is(callErr, model.ErrModelPriceExpired) || errors.Is(callErr, model.ErrOutputLimitExceeded) {
		a.State = "unsent"
	}
	// Provider receipts arriving after a cancellation must still be accounted for.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), receiptTimeout)
	defer cancel()
	if err := l.questions.store.CompleteAttempt(recordCtx, l.id, a); err != nil {
		return nil, err
	}
	if a.State == "unknown" {
		return nil, errUnknownCharge
	}
	if callErr != nil {
		return nil, callErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
func (l *questionLoop) verify(ctx context.Context, raw string) ([]KnowledgeClaim, error) {
	if !l.searched {
		return nil, errInvalidAnswer
	}
	if err := l.checkPins(ctx, l.pins); err != nil {
		return nil, err
	}
	var answer struct {
		Claims *[]struct{ Text, Ref, Quote string } `json:"claims"`
	}
	if err := json.Unmarshal([]byte(raw), &answer); err != nil || answer.Claims == nil || len(*answer.Claims) > 12 {
		return nil, errInvalidAnswer
	}
	claims := []KnowledgeClaim{}
	for _, c := range *answer.Claims {
		e, ok := l.read[c.Ref]
		quote := strings.TrimSpace(c.Quote)
		claim := strings.TrimSpace(c.Text)
		if !ok || claim == "" || quote == "" || !strings.Contains(e.Excerpt, quote) {
			return nil, errInvalidAnswer
		}
		claims = append(claims, KnowledgeClaim{Text: claim, Quote: quote, Citation: e.EvidencePin})
	}
	return claims, nil
}
