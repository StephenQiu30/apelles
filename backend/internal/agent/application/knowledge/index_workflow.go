package knowledge

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/creation"
)

type IndexJob struct {
	creation.IndexVersion
	State  string
	Config string
}
type IndexJobs interface {
	Reconcile(context.Context, []creation.IndexVersion) error
	Next(context.Context, func(context.Context, IndexJob) error) (bool, error)
	States(context.Context, ProductionScope) (map[string]string, error)
	Retry(context.Context, creation.IndexVersion) error
}
type VectorHit struct {
	Key     string `json:"version_key"`
	Locator string `json:"locator"`
}
type ProductionVectors interface {
	Replace(context.Context, IndexJob, string, []string) error
	Remove(context.Context, IndexJob) error
	Search(context.Context, string, string, []string, string) ([]VectorHit, error)
}
type SourceStatus struct {
	creation.SourceVersion
	State string `json:"state" binding:"required"`
}
type SourceStatuses struct {
	Items []SourceStatus `json:"items" binding:"required"`
}

func (r *ProductionRAG) Statuses(ctx context.Context, scope ProductionScope) (SourceStatuses, error) {
	scope = scopePurpose(scope)
	out := SourceStatuses{Items: []SourceStatus{}}
	if err := r.Authorize(ctx, scope); err != nil {
		return out, err
	}
	refs, err := r.authority.EvidenceVersions(ctx, scope, true)
	if err != nil {
		return out, err
	}
	states, err := r.jobs.States(ctx, scope)
	if err != nil {
		return out, err
	}
	for _, src := range refs {
		state := states[IndexKey(creation.IndexVersion{WorkspaceID: scope.WorkspaceID, IPID: scope.IPID, SourceID: src.SourceID, SourceVersionID: src.SourceVersionID})]
		if len(src.Purposes) == 0 {
			state = "inactive"
		} else if state == "" {
			state = "processing"
		}
		out.Items = append(out.Items, SourceStatus{src, state})
	}
	return out, nil
}
func (r *ProductionRAG) Grant(ctx context.Context, scope ProductionScope, src, ver, purpose string, grant bool) error {
	if purpose != "production" && purpose != "remix" && purpose != "public_browse" {
		return ErrEvidenceInvalid
	}
	return r.authority.SetEvidencePurpose(ctx, scope, src, ver, purpose, grant)
}
func (r *ProductionRAG) Retry(ctx context.Context, scope ProductionScope, src, ver string) error {
	status, err := r.Statuses(ctx, scope)
	if err != nil {
		return err
	}
	for _, source := range status.Items {
		if src == source.SourceID && ver == source.SourceVersionID && source.State == "failed" {
			return r.jobs.Retry(ctx, creation.IndexVersion{WorkspaceID: scope.WorkspaceID, IPID: scope.IPID, SourceID: src, SourceVersionID: ver})
		}
	}
	return ErrEvidenceInvalid
}
func (r *ProductionRAG) Reconcile(ctx context.Context) error {
	manifest, err := r.authority.IndexManifest(ctx)
	if err != nil {
		return err
	}
	return r.jobs.Reconcile(ctx, manifest)
}
func (r *ProductionRAG) ProcessNext(ctx context.Context) (bool, error) {
	return r.jobs.Next(ctx, func(ctx context.Context, job IndexJob) error {
		if job.State == "removing" {
			return r.vectors.Remove(ctx, job)
		}
		title, body, err := r.authority.IndexSource(ctx, job.WorkspaceID, job.IPID, job.SourceID, job.SourceVersionID)
		if err != nil {
			return err
		}
		return r.vectors.Replace(ctx, job, title, chunkText(body))
	})
}
func (r *ProductionRAG) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := r.Reconcile(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.WarnContext(ctx, "Production index reconciliation unavailable")
		} else {
			for i := 0; i < 64; i++ {
				jobCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
				found, err := r.ProcessNext(jobCtx)
				cancel()
				if err != nil || !found {
					break
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
