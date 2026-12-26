package agent

import (
	"context"
	"errors"

	"github.com/StephenQiu30/apelles/backend/internal/agent/adapter/http/assistant"
	agentpg "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/agent"
	usagepg "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/usage"
	providerapi "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/provider"
	usageapp "github.com/StephenQiu30/apelles/backend/internal/agent/application/usage"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps allows tests and callers to inject explicit collaborators without trusting unverified headers.
type Deps struct {
	DBPool          *pgxpool.Pool
	SessionResolver assistant.SessionResolver
	UsageService    *usageapp.Service
	ModelClient     *providerapi.Client
}

// Module wires the Agent governance, model catalog, and budget use cases.
type Module struct {
	models                          *providerapi.Client
	budget                          *usageapp.Service
	questionModel, questionProvider string
	http                            *assistant.Handler
}

// RegisterRoutes adds Agent governance endpoints to the application router.
func (m *Module) RegisterRoutes(router gin.IRouter) { m.http.RegisterRoutes(router) }

// New builds the Agent governance module with PostgreSQL storage and its application dependencies.
func New(pool *pgxpool.Pool, cfg Config, resolve identity.SessionResolver) *Module {
	return NewWithDeps(cfg, Deps{
		DBPool: pool,
		SessionResolver: func(ctx context.Context, token string) (*assistant.Actor, error) {
			actor, err := resolve(ctx, token)
			if errors.Is(err, identity.ErrInactiveAccount) {
				return nil, assistant.ErrAccountSuspended
			}
			if errors.Is(err, identity.ErrInvalidSession) {
				return nil, assistant.ErrUnauthorized
			}
			if err != nil {
				return nil, assistant.ErrIdentityUnavailable
			}
			return &assistant.Actor{
				UserID:        actor.ID,
				Email:         actor.Email,
				EmailVerified: actor.EmailVerified,
				Roles:         actor.Roles,
				AccountStatus: actor.Status,
			}, nil
		},
	})
}

// NewWithDeps builds the Agent governance module with explicit dependencies.
func NewWithDeps(cfg Config, deps Deps) *Module {
	pool := deps.DBPool
	resolver := deps.SessionResolver
	if resolver == nil {
		resolver = func(context.Context, string) (*assistant.Actor, error) { return nil, assistant.ErrUnauthorized }
	}

	usageSvc := deps.UsageService
	if usageSvc == nil {
		var store usageapp.Store
		if pool != nil {
			store = usagepg.NewStore(pool)
		}
		usageSvc = usageapp.NewServiceWithStore(store)
	}

	modelCli := deps.ModelClient
	if modelCli == nil {
		modelCli = providerapi.NewClientWithOptions(providerapi.ClientOptions{
			Endpoints: map[string]providerapi.Endpoint{
				"deepseek":   cfg.DeepSeek,
				"openrouter": cfg.OpenRouter,
				"volcengine": cfg.Volcengine,
				"openai":     cfg.OpenAI,
			},
			AllowLocalSimulation: cfg.AllowLocalSimulation,
			DBPool:               pool,
		})
	}

	var audit assistant.QuestionAuditStore
	if pool != nil {
		audit = agentpg.NewQuestions(pool)
	}
	return &Module{
		models:           modelCli,
		budget:           usageSvc,
		questionModel:    cfg.KnowledgeModel,
		questionProvider: cfg.KnowledgeProvider,
		http:             assistant.NewHandler(resolver, usageSvc, modelCli, audit),
	}
}
