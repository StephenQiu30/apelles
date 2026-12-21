package creation

import (
	"context"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

type EvidenceScope = domain.EvidenceScope
type SourceVersion = domain.SourceVersion
type EvidenceSource = domain.EvidenceSource

var ErrEvidenceDenied = domain.ErrMembershipNotFound

func (m *Module) AuthorizeEvidence(ctx context.Context, scope EvidenceScope) error {
	return m.evidence.AuthorizeEvidence(ctx, scope)
}
func (m *Module) EvidenceVersions(ctx context.Context, scope EvidenceScope, manage bool) ([]SourceVersion, error) {
	return m.evidence.EvidenceVersions(ctx, scope, manage)
}
func (m *Module) ReadEvidenceSource(ctx context.Context, scope EvidenceScope, src, ver string) (EvidenceSource, error) {
	return m.evidence.ReadEvidenceSource(ctx, scope, src, ver)
}
func (m *Module) SetEvidencePurpose(ctx context.Context, scope EvidenceScope, src, ver, purpose string, grant bool) error {
	return m.evidence.SetEvidencePurpose(ctx, scope, src, ver, purpose, grant)
}
func (m *Module) IndexSource(ctx context.Context, ws, ip, src, ver string) (string, string, error) {
	return m.evidence.IndexSource(ctx, ws, ip, src, ver)
}

type IndexVersion = domain.IndexVersion

func (m *Module) IndexManifest(ctx context.Context) ([]IndexVersion, error) {
	return m.evidence.IndexManifest(ctx)
}

func (m *Module) PublishedEvidenceScope(ctx context.Context, work, user, purpose string) (EvidenceScope, error) {
	return m.evidence.PublishedEvidenceScope(ctx, work, user, purpose)
}
