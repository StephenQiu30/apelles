package agent

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/agent/adapter/agentservice"
	"github.com/StephenQiu30/apelles/backend/internal/agent/adapter/http/production"
	agentpg "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/agent"
	app "github.com/StephenQiu30/apelles/backend/internal/agent/application/agent"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

func NewKnowledgeQuestions(
	pool *pgxpool.Pool,
	m *Module,
	rag app.EvidenceAccess,
	runner app.KnowledgeRunner,
	resolve identity.SessionResolver,
	lifecycle context.Context,
	background *sync.WaitGroup,
) production.QuestionsHandler {
	q := app.NewQuestions(lifecycle, agentpg.NewQuestions(pool), rag, runner, m.models, m.budget, m.questionProvider, m.questionModel)
	if lifecycle != nil && pool != nil {
		background.Go(func() {
			defer q.Wait()
			timer := time.NewTicker(time.Minute)
			defer timer.Stop()
			for {
				if err := q.Recover(lifecycle); err != nil && lifecycle.Err() == nil {
					slog.Error("knowledge run recovery unavailable")
				}
				select {
				case <-lifecycle.Done():
					return
				case <-timer.C:
				}
			}
		})
	}
	return production.QuestionsHandler{Questions: q, Resolver: resolve}
}

func newRemoteKnowledgeRunner(cfg Config) *agentservice.Runner {
	return agentservice.NewRunner(cfg.AgentServiceURL, cfg.AgentServiceToken, cfg.AgentCallbackURL)
}
