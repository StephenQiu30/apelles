package agent

import (
	"context"
	"net/http"
	"sync"

	memoryhttp "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/http/memory"
	memorypg "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/memory"
	memoryapp "github.com/StephenQiu30/apelles/backend/internal/agent/application/memory"
	"github.com/StephenQiu30/apelles/backend/internal/creation"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RuntimeDeps provides the minimal cross-domain ports required by the Agent module.
type RuntimeDeps struct {
	Pool           *pgxpool.Pool
	Config         Config
	Tasks          *TaskModule
	Lifecycle      context.Context
	Background     *sync.WaitGroup
	ResolveSession identity.SessionResolver
	Production     *creation.Module
}

// Mount wires the Agent domain as a self-contained module. When Config.Disabled
// is true, no Agent background workers, knowledge indexers, Kafka publishers, or
// model runners are initialized, and Agent endpoints return 503 without
// impacting other business modules.
func Mount(router *gin.Engine, deps RuntimeDeps) {
	if deps.Config.Disabled {
		registerDisabledRoutes(router)
		return
	}

	background := deps.Background
	if background == nil {
		background = new(sync.WaitGroup)
	}

	rag := NewProductionRAG(deps.Pool, deps.Production, deps.Config)
	agents := New(deps.Pool, deps.Config, deps.ResolveSession)
	agents.RegisterRoutes(router)
	RegisterKnowledgeRoutes(router, rag, deps.ResolveSession)

	knowledgeRunner := newRemoteKnowledgeRunner(deps.Config)
	knowledgeRunner.RegisterRoutes(router)
	questions := NewKnowledgeQuestions(deps.Pool, agents, rag, knowledgeRunner, deps.ResolveSession, deps.Lifecycle, background)
	questions.RegisterRoutes(router)

	if deps.Config.AgentServiceToken != "" {
		memService := memoryapp.NewService(memorypg.NewStore(deps.Pool))
		memoryhttp.Register(router, memService, deps.Config.AgentServiceToken)
	}

	if deps.Tasks != nil {
		deps.Tasks.RegisterRoutes(router)
		if deps.Lifecycle != nil {
			background.Go(func() { deps.Tasks.Run(deps.Lifecycle) })
		}
	}
	if deps.Lifecycle != nil && deps.Pool != nil {
		background.Go(func() { rag.Run(deps.Lifecycle) })
	}
}

func registerDisabledRoutes(router gin.IRouter) {
	disabled := func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "agent_service_disabled"})
	}
	router.Any("/api/assistant/*path", disabled)
	router.Any("/api/studio/workspaces/:workspaceId/ips/:ipId/knowledge/*path", disabled)
	router.Any("/api/works/:workId/knowledge/*path", disabled)
	router.Any("/api/works/:workId/remix/knowledge/*path", disabled)
	router.Any("/internal/agent/*path", disabled)
}
