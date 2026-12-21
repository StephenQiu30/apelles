package app

import (
	"context"
	"sync"

	"github.com/StephenQiu30/apelles/backend/internal/agent"
	"github.com/StephenQiu30/apelles/backend/internal/commerce"
	"github.com/StephenQiu30/apelles/backend/internal/community"
	"github.com/StephenQiu30/apelles/backend/internal/creation"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/learning"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Options configures the HTTP server and its modules.
type Options struct {
	Lifecycle             context.Context
	Background            *sync.WaitGroup
	AssetStorage          creation.AssetStorage
	Agent                 agent.Config
	AgentTasks            *agent.TaskModule
	PlaybackSigningSecret string
	PaymentWebhookSecret  string
	SwaggerEnabled        bool
}

// New wires all modules to the same router and database. The caller owns pool
// and registers the generated Swagger document when enabling Swagger.
func New(pool *pgxpool.Pool, accounts *identity.Module, opts Options) *gin.Engine {
	grants := commerce.NewGrants(pool)
	courses := learning.New(pool, accounts.ResolveSession, grants, opts.PlaybackSigningSecret)
	production := creation.New(pool, accounts, opts.AssetStorage)
	discussions := community.New(pool, accounts.ResolveSession, courses.DiscussionAccess, production.WorkPublished)
	billing := commerce.New(pool, grants, accounts.ResolveSession, courses, discussions.Notify, opts.PaymentWebhookSecret)

	router := newRouter(pool, opts.SwaggerEnabled)
	accounts.RegisterRoutes(router)
	production.RegisterRoutes(router)
	billing.RegisterRoutes(router)
	courses.RegisterRoutes(router)
	discussions.RegisterRoutes(router)

	background := opts.Background
	if background == nil {
		background = new(sync.WaitGroup)
	}
	agent.Mount(router, agent.RuntimeDeps{
		Pool:           pool,
		Config:         opts.Agent,
		Tasks:          opts.AgentTasks,
		Lifecycle:      opts.Lifecycle,
		Background:     background,
		ResolveSession: accounts.ResolveSession,
		Production:     production,
	})
	if opts.Lifecycle != nil && pool != nil {
		background.Go(func() { production.RunRenders(opts.Lifecycle) })
	}
	return router
}
