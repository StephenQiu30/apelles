package agent

import (
	"context"
	"errors"

	app "github.com/StephenQiu30/apelles/backend/internal/agent/application/agent"
	k "github.com/StephenQiu30/apelles/backend/internal/agent/application/knowledge"
	usagedomain "github.com/StephenQiu30/apelles/backend/internal/agent/domain/usage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Questions struct{ db *pgxpool.Pool }

func NewQuestions(db *pgxpool.Pool) *Questions { return &Questions{db} }

const questionColumns = "id::text,question,state,stage,created_at,previous_id,claims,evidence_pins"

func scanQuestion(row pgx.Row) (app.StoredQuestion, error) {
	var r app.StoredQuestion
	err := row.Scan(&r.ID, &r.Question, &r.State, &r.Stage, &r.CreatedAt, &r.PreviousID, &r.Claims, &r.Pins)
	if errors.Is(err, pgx.ErrNoRows) {
		err = app.ErrQuestionMissing
	}
	return r, err
}
func (s *Questions) Register(ctx context.Context, scope k.ProductionScope, req app.QuestionRequest) (app.StoredQuestion, bool, error) {
	row, err := scanQuestion(s.db.QueryRow(ctx, `INSERT INTO knowledge_question_runs(workspace_id,ip_id,user_id,work_id,request_key,question,previous_id) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(workspace_id,user_id,request_key) DO NOTHING RETURNING `+questionColumns, scope.WorkspaceID, scope.IPID, scope.UserID, scope.WorkID, req.RequestKey, req.Question, req.PreviousID))
	if !errors.Is(err, app.ErrQuestionMissing) {
		return row, err == nil, err
	}
	// A second statement sees committed concurrent inserts even under READ COMMITTED.
	row, err = scanQuestion(s.db.QueryRow(ctx, `SELECT `+questionColumns+` FROM knowledge_question_runs WHERE workspace_id=$1 AND ip_id=$2 AND user_id=$3 AND work_id=$4 AND request_key=$5 AND question=$6 AND previous_id=$7`, scope.WorkspaceID, scope.IPID, scope.UserID, scope.WorkID, req.RequestKey, req.Question, req.PreviousID))
	if errors.Is(err, app.ErrQuestionMissing) {
		err = app.ErrQuestionConflict
	}
	return row, false, err
}
func (s *Questions) Get(ctx context.Context, scope k.ProductionScope, id string) (app.StoredQuestion, error) {
	return scanQuestion(s.db.QueryRow(ctx, `SELECT `+questionColumns+` FROM knowledge_question_runs WHERE id::text=$1 AND workspace_id=$2 AND ip_id=$3 AND user_id=$4 AND work_id=$5`, id, scope.WorkspaceID, scope.IPID, scope.UserID, scope.WorkID))
}
func (s *Questions) List(ctx context.Context, scope k.ProductionScope) ([]app.QuestionSummary, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text,question,state,stage,created_at FROM knowledge_question_runs WHERE workspace_id=$1 AND ip_id=$2 AND user_id=$3 AND work_id=$4 ORDER BY created_at DESC LIMIT 50`, scope.WorkspaceID, scope.IPID, scope.UserID, scope.WorkID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[app.QuestionSummary])
}
func (s *Questions) Stage(ctx context.Context, id, stage string) error {
	tag, err := s.db.Exec(ctx, `UPDATE knowledge_question_runs SET stage=$2 WHERE id=$1 AND state='running' AND NOT cancel_requested`, id, stage)
	if err == nil && tag.RowsAffected() == 0 {
		return context.Canceled
	}
	return err
}
func (s *Questions) Finish(ctx context.Context, id, state, stage string, claims []app.KnowledgeClaim, pins []k.EvidencePin) error {
	if claims == nil {
		claims = []app.KnowledgeClaim{}
	}
	if pins == nil {
		pins = []k.EvidencePin{}
	}
	_, err := s.db.Exec(ctx, `UPDATE knowledge_question_runs SET state=CASE WHEN cancel_requested THEN 'cancelled' WHEN $2='usage_pending' AND EXISTS(SELECT 1 FROM ai_budget_reconciliations WHERE reservation_id=$6||knowledge_question_runs.id::text AND state='resolved') THEN 'usage_reconciled' ELSE $2 END,stage=$3,claims=CASE WHEN cancel_requested THEN '[]'::jsonb ELSE $4::jsonb END,evidence_pins=$5 WHERE id=$1 AND state='running'`, id, state, stage, claims, pins, usagedomain.KnowledgeReservationPrefix)
	return err
}
func (s *Questions) Interrupted(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text FROM knowledge_question_runs WHERE state='running' AND created_at<now()-interval '2 minutes'`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (s *Questions) Cancel(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, `UPDATE knowledge_question_runs SET cancel_requested=true WHERE id=$1 AND state='running'`, id)
	return err
}
func (s *Questions) BeginAttempt(ctx context.Context, id string, a app.ModelAttempt) error {
	_, err := s.db.Exec(ctx, `INSERT INTO knowledge_model_attempts(run_id,ordinal,provider,model,price_version,estimate_cents,state) VALUES ($1,$2,$3,$4,$5,$6,'sent')`, id, a.Ordinal, a.Provider, a.Model, a.PriceVersion, a.Estimate)
	return err
}
func (s *Questions) CompleteAttempt(ctx context.Context, id string, a app.ModelAttempt) error {
	_, err := s.db.Exec(ctx, `UPDATE knowledge_model_attempts SET state=$3,provider_request_id=$4,prompt_tokens=$5,completion_tokens=$6,cost_cents=$7 WHERE run_id=$1 AND ordinal=$2 AND state='sent'`, id, a.Ordinal, a.State, a.RequestID, a.Input, a.Output, a.Cost)
	return err
}
func (s *Questions) Attempts(ctx context.Context, id string) ([]app.ModelAttempt, error) {
	rows, err := s.db.Query(ctx, `SELECT ordinal,state,provider,model,price_version,estimate_cents,provider_request_id,prompt_tokens,completion_tokens,cost_cents FROM knowledge_model_attempts WHERE run_id=$1 ORDER BY ordinal`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[app.ModelAttempt])
}

// Audit lists run outcomes and receipts without selecting prompts, answers or source text.
func (s *Questions) Audit(ctx context.Context) ([]app.QuestionAudit, error) {
	rows, err := s.db.Query(ctx, `SELECT r.id::text,r.state,r.stage,r.created_at,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('ordinal',a.ordinal,'state',a.state,'provider',a.provider,'model',a.model,
 'priceVersion',a.price_version,'estimateCents',a.estimate_cents,'providerRequestId',a.provider_request_id,
 'promptTokens',a.prompt_tokens,'completionTokens',a.completion_tokens,'costCents',a.cost_cents) ORDER BY a.ordinal)
 FROM knowledge_model_attempts a WHERE a.run_id=r.id),'[]'::jsonb) FROM knowledge_question_runs r ORDER BY r.created_at DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[app.QuestionAudit])
}
