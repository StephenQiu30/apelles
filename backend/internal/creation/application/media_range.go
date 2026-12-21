package application

import (
	"context"
	"fmt"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

// ByteRange is a normalized inclusive interval within a pinned artifact.
type ByteRange struct{ First, Last int64 }

func (r ByteRange) Length() int64 { return r.Last - r.First + 1 }
func (r ByteRange) ContentRange(total int64) string {
	return fmt.Sprintf("bytes %d-%d/%d", r.First, r.Last, total)
}

type rangedStorage interface {
	OpenRange(context.Context, domain.AssetObject, ByteRange) (StoredAsset, error)
}

// OpenPlayback opens exactly one provider GET. Backends without partial reads
// retain ordinary full-response semantics.
func (d *Delivery) OpenPlayback(ctx context.Context, ref domain.AssetObject, span *ByteRange) (StoredAsset, bool, error) {
	storage, ok := d.storage.(rangedStorage)
	if span == nil || !ok {
		obj, err := d.OpenArtifact(ctx, ref)
		return obj, false, err
	}
	if span.First < 0 || span.Last < span.First || span.Last >= ref.Size {
		return StoredAsset{}, false, ErrAssetObject
	}
	obj, err := storage.OpenRange(ctx, ref, *span)
	if err != nil {
		return StoredAsset{}, false, err
	}
	if obj.Version != ref.Version || obj.ContentType != "video/mp4" || obj.Size != span.Length() {
		obj.Body.Close()
		return StoredAsset{}, false, ErrAssetObject
	}
	return obj, true, nil
}
