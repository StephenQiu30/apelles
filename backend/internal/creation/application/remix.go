package application

import (
	"context"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

// Remixes stores private author drafts, immutable submissions and public projections.
type Remixes interface {
	RemixBrief(context.Context, string) (domain.RemixBrief, error)
	RemixDesk(context.Context, string, string) (domain.RemixDesk, error)
	SaveRemix(context.Context, string, string, domain.RemixDraft) (domain.RemixDraft, error)
	SubmitRemix(context.Context, string, string, int) error
	ReviewList(context.Context, domain.WorkspaceActor, string, string) ([]domain.RemixSubmission, error)
	ReviewRemix(context.Context, domain.WorkspaceActor, string, string, string, string, string) error
	PublicRemixes(context.Context, string) ([]domain.PublicRemix, error)
	RemixObject(context.Context, string, string, string) (domain.AssetObject, error)
}

func (d *Delivery) OpenRemix(ctx context.Context, ref domain.AssetObject) (StoredAsset, error) {
	if d.storage == nil {
		return StoredAsset{}, ErrAssetStorage
	}
	obj, err := d.storage.Open(ctx, ref.Key, ref.Version)
	if err != nil {
		return StoredAsset{}, err
	}
	if obj.Version != ref.Version || obj.ContentType != ref.ContentType || obj.Size != ref.Size {
		obj.Body.Close()
		return StoredAsset{}, ErrAssetObject
	}
	return obj, nil
}
