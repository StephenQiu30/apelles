// Package creation assembles the original IP production module.
package creation

import (
	"context"
	"errors"
	"os"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/http/studio"
	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/postgres"
	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/remotion"
	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Module wires the creation use cases and adapters.
type Module struct {
	sessions identity.SessionResolver
	delivery *application.Delivery
	evidence *postgres.Store
	http     *studio.Handler
	policy   *application.AssetPolicy
}

// New builds the creation module on the shared PostgreSQL pool.
func New(pool *pgxpool.Pool, accounts *identity.Module, storage AssetStorage) *Module {
	store := postgres.NewStore(pool)
	policy := application.NewAssetPolicy(store)
	dir := os.Getenv("STUDIO_RENDER_RUNTIME")
	if dir == "" {
		dir = "internal/creation/adapter/remotion/runtime"
	}
	delivery := application.NewDelivery(store, storage, remotion.Renderer{Directory: dir, Browser: os.Getenv("STUDIO_RENDER_BROWSER")})
	return &Module{sessions: accounts.ResolveSession, delivery: delivery, evidence: store, policy: policy, http: studio.NewHandler(application.NewAccess(accounts.ResolveSession, store), application.NewProjects(store, accounts.DisplayNames), application.NewCanons(store), application.NewAssets(store, storage), policy, &application.Episodes{EpisodeStore: store})}
}

// RegisterRoutes adds creation endpoints to the application router.
func (m *Module) RegisterRoutes(router gin.IRouter) {
	m.http.RegisterRoutes(router)
	m.http.RegisterDelivery(router, m.delivery)
	m.http.RegisterRemix(router, m.evidence, m.delivery, m.sessions)
}

// RunRenders processes persisted review jobs during the application lifetime.
func (m *Module) RunRenders(ctx context.Context) { m.delivery.Run(ctx) }

// WorkPublished rechecks the live release and its pinned asset rights for discussions.
func (m *Module) WorkPublished(ctx context.Context, id string) (bool, error) {
	_, err := m.delivery.PublicWork(ctx, id)
	if errors.Is(err, domain.ErrReleaseNotFound) {
		return false, nil
	}
	return err == nil, err
}
