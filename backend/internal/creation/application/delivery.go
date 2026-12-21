package application

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

// ArtifactStorage writes a private immutable MP4 and returns its provider version.
type ArtifactStorage interface {
	AssetStorage
	SaveArtifact(ctx context.Context, key string, body io.Reader, size int64) (string, error)
}
type DeliveryStore interface {
	Freeze(context.Context, domain.WorkspaceActor, string, string, string, map[string]string) (domain.RenderJob, error)
	Jobs(context.Context, domain.WorkspaceActor, string, string) ([]domain.RenderJob, error)
	ClaimRender(context.Context) (*domain.RenderAttempt, error)
	RenderInputs(context.Context, domain.RenderAttempt) ([]domain.RenderInput, error)
	FinishRender(context.Context, domain.RenderAttempt, string, string, int64) error
	StudioArtifact(context.Context, domain.WorkspaceActor, string, string, string) (domain.AssetObject, error)
	PublicationState(context.Context, domain.WorkspaceActor, string, string) (domain.PublicationState, error)
	PreviewRelease(context.Context, domain.WorkspaceActor, string, string, string, domain.ReleaseCopy) (domain.Release, error)
	Publish(context.Context, domain.WorkspaceActor, string, string, string, string, domain.ReleaseCopy) (string, error)
	WithdrawRelease(context.Context, domain.WorkspaceActor, string, string, string, string) error
	PublicWorks(context.Context) ([]domain.Release, error)
	PublicIP(context.Context, string) (domain.PublicIP, error)
	PublicWork(context.Context, string) (domain.Release, error)
	PublicArtifact(context.Context, string, string) (domain.AssetObject, error)
}
type Renderer interface {
	Render(ctx context.Context, inputs []domain.RenderInput, storage ArtifactStorage, key string) (version string, size int64, err error)
}
type Delivery struct {
	DeliveryStore
	storage  ArtifactStorage
	renderer Renderer
}

func NewDelivery(store DeliveryStore, storage AssetStorage, renderer Renderer) *Delivery {
	objects, _ := storage.(ArtifactStorage)
	return &Delivery{store, objects, renderer}
}

// Run resumes queued work and expired attempts. The database grants one timed
// lease and accepts completion only from that attempt.
func (d *Delivery) Run(ctx context.Context) {
	if d.storage == nil || d.renderer == nil {
		return
	}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		hasJob, err := d.ProcessNext(ctx)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "studio render failed", "error", err)
		}
		if hasJob && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (d *Delivery) ProcessNext(ctx context.Context) (bool, error) {
	if d.storage == nil || d.renderer == nil {
		return false, ErrAssetStorage
	}
	job, err := d.ClaimRender(ctx)
	if err != nil || job == nil {
		return false, err
	}
	attempt, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	key := "studio-renders/" + job.JobID + "/" + job.Token + ".mp4"
	inputs, err := d.RenderInputs(attempt, *job)
	var version string
	var size int64
	if err == nil {
		version, size, err = d.renderer.Render(attempt, inputs, d.storage, key)
	}
	if err != nil || size <= 0 || version == "" || version == "null" {
		version = ""
		if err == nil {
			err = ErrAssetObject
		}
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	return true, errors.Join(err, d.FinishRender(ctx, *job, key, version, size))
}
func (d *Delivery) OpenArtifact(ctx context.Context, ref domain.AssetObject) (StoredAsset, error) {
	if d.storage == nil {
		return StoredAsset{}, ErrAssetStorage
	}
	obj, err := d.storage.Open(ctx, ref.Key, ref.Version)
	if err != nil {
		return StoredAsset{}, err
	}
	if obj.Version != ref.Version || obj.ContentType != "video/mp4" || obj.Size != ref.Size {
		obj.Body.Close()
		return StoredAsset{}, ErrAssetObject
	}
	return obj, nil
}

func (d *Delivery) Start(ctx context.Context, actor domain.WorkspaceActor, ip, work, board string, notes map[string]string) (domain.RenderJob, error) {
	if d.storage == nil || d.renderer == nil {
		return domain.RenderJob{}, ErrAssetStorage
	}
	return d.Freeze(ctx, actor, ip, work, board, notes)
}

// PublishChecked confirms that the immutable rendered object is still readable before switching snapshots.
func (d *Delivery) PublishChecked(ctx context.Context, actor domain.WorkspaceActor, ip, work, render, expected string, copy domain.ReleaseCopy) (string, error) {
	// Check the publisher grant and proposed projection before accessing private bytes.
	if _, err := d.PreviewRelease(ctx, actor, ip, work, render, copy); err != nil {
		return "", err
	}
	ref, err := d.StudioArtifact(ctx, actor, ip, work, render)
	if err != nil {
		return "", err
	}
	object, err := d.OpenArtifact(ctx, ref)
	if err != nil {
		return "", err
	}
	defer object.Body.Close()
	if err := verifyFilmContainer(object.Body, object.Size); err != nil {
		return "", err
	}
	return d.Publish(ctx, actor, ip, work, render, expected, copy)
}
