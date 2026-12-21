package creation

import (
	"context"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

// ErrAttributionNotFound indicates that the version has no current public attribution.
var ErrAttributionNotFound = application.ErrAttributionNotFound

// AssetAttribution is the scope and credit a publication can display.
type AssetAttribution = domain.AssetAttribution

// CheckOpenAssetUse lets a downstream domain recheck the grant for an exact
// version before publication or remix use. The caller verifies its own resource
// state and the actor's access. A returned revision is for tracing, not a token.
func (m *Module) CheckOpenAssetUse(ctx context.Context, workspaceID, ipID, versionID, purpose string) (int64, bool, error) {
	return m.policy.CheckOpenAssetUse(ctx, workspaceID, ipID, versionID, purpose)
}

// PublicAssetAttribution reads only the credit and scope opened for display.
// A publication consumer must also authorize access to its published snapshot.
func (m *Module) PublicAssetAttribution(ctx context.Context, workspaceID, ipID, versionID string) (AssetAttribution, error) {
	return m.policy.PublicAssetAttribution(ctx, workspaceID, ipID, versionID)
}

// AssetWithdrawal identifies a revoked use. The workspace and cursor together
// form a stable processing key for replay.
type AssetWithdrawal = domain.AssetWithdrawal

// ReadAssetWithdrawals reads up to limit (1–500) committed withdrawals in cursor
// order for one workspace. Start at zero. Each consumer stores its cursor after
// successfully reviewing its own references to the event's version and purpose.
func (m *Module) ReadAssetWithdrawals(ctx context.Context, workspaceID string, after int64, limit int) ([]AssetWithdrawal, error) {
	return m.policy.ReadAssetWithdrawals(ctx, workspaceID, after, limit)
}
