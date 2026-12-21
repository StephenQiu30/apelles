package application

import (
	"context"
	"errors"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

var (
	ErrInvalidAssetDecision = errors.New("invalid asset purpose or decision")
	ErrAssetPolicyConflict  = errors.New("asset policy revision changed")
	ErrAttributionNotFound  = errors.New("public attribution not found")
)

// AssetPolicyStore verifies project access on every read or change.
type AssetPolicyStore interface {
	ReadAssetWithdrawals(context.Context, string, int64, int) ([]domain.AssetWithdrawal, error)
	GetAssetPolicy(context.Context, domain.WorkspaceActor, string, string) (domain.AssetPolicy, error)
	SetAssetPurpose(context.Context, domain.WorkspaceActor, string, string, string, string, int64) (domain.AssetPolicy, error)
	AssetPolicyAudit(context.Context, domain.WorkspaceActor, string, string) ([]domain.PolicyEvent, error)
	AuthorizeAsset(context.Context, domain.WorkspaceActor, string, string, string) (domain.AssetAuthorization, error)
	CheckOpenAssetUse(context.Context, string, string, string, string) (int64, bool, error)
	PublicAssetAttribution(context.Context, string, string, string) (domain.AssetAttribution, error)
}

// AssetPolicy controls independent uses of an exact asset version.
type AssetPolicy struct {
	AssetPolicyStore
}

func NewAssetPolicy(store AssetPolicyStore) *AssetPolicy {
	return &AssetPolicy{AssetPolicyStore: store}
}

func grantDecision(purpose string) string {
	switch purpose {
	case "production", "browse", "download":
		return "approve"
	case "public_browse", "remix", "publish":
		return "open"
	default:
		return ""
	}
}

// SetAssetPurpose requires an explicit valid decision and the last observed revision.
func (p *AssetPolicy) SetAssetPurpose(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID, purpose, decision string, expectedRevision int64) (domain.AssetPolicy, error) {
	grant := grantDecision(purpose)
	if grant == "" || (decision != grant && decision != "withdraw") || expectedRevision < 0 {
		return domain.AssetPolicy{}, ErrInvalidAssetDecision
	}
	return p.AssetPolicyStore.SetAssetPurpose(ctx, actor, ipID, versionID, purpose, decision, expectedRevision)
}

// AuthorizeAsset checks live membership and the permission for the requested use.
func (p *AssetPolicy) AuthorizeAsset(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID, purpose string) (domain.AssetAuthorization, error) {
	if grantDecision(purpose) == "" {
		return domain.AssetAuthorization{}, ErrInvalidAssetDecision
	}
	return p.AssetPolicyStore.AuthorizeAsset(ctx, actor, ipID, versionID, purpose)
}

// CheckOpenAssetUse checks only the rights holder's grant. Consumers also verify
// their own current publication, claim or submission and the actor's access to it.
func (p *AssetPolicy) CheckOpenAssetUse(ctx context.Context, workspaceID, ipID, versionID, purpose string) (int64, bool, error) {
	if grantDecision(purpose) != "open" {
		return 0, false, ErrInvalidAssetDecision
	}
	return p.AssetPolicyStore.CheckOpenAssetUse(ctx, workspaceID, ipID, versionID, purpose)
}

// ReadAssetWithdrawals returns a bounded page after the consumer's last durable cursor.
func (p *AssetPolicy) ReadAssetWithdrawals(ctx context.Context, workspaceID string, after int64, limit int) ([]domain.AssetWithdrawal, error) {
	if workspaceID == "" || after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("invalid workspace, withdrawal cursor or page size")
	}
	return p.AssetPolicyStore.ReadAssetWithdrawals(ctx, workspaceID, after, limit)
}
