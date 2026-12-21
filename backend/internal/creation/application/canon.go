package application

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

// ErrInvalidCanon means the client supplied an invalid setting or draft.
var ErrInvalidCanon = errors.New("invalid canon")

// CanonStore checks current IP permissions together with each operation.
type CanonStore interface {
	SetCanonReviewer(context.Context, domain.WorkspaceActor, string, string, bool) error
	ListCanons(context.Context, domain.WorkspaceActor, string) ([]domain.Canon, error)
	CreateCanon(context.Context, domain.WorkspaceActor, string, string, string, string) (domain.Canon, error)
	CreateCanonVersion(context.Context, domain.WorkspaceActor, string, string, string) (domain.CanonVersion, error)
	ApproveCanon(context.Context, domain.WorkspaceActor, string, string, string, string) (domain.CanonVersion, error)
	ListConfirmedCanons(context.Context, domain.WorkspaceActor, string) ([]domain.CanonReference, error)
	ReadCanon(context.Context, domain.WorkspaceActor, string, string, string) (domain.CanonReference, error)
}

// Canons manages versioned settings and approved production references.
type Canons struct {
	CanonStore
}

// NewCanons builds the setting service.
func NewCanons(store CanonStore) *Canons { return &Canons{CanonStore: store} }

// CreateCanon opens a setting with its first draft.
func (s *Canons) CreateCanon(ctx context.Context, actor domain.WorkspaceActor, ipID, kind, title, content string) (domain.Canon, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > 120 || strings.TrimSpace(content) == "" {
		return domain.Canon{}, ErrInvalidCanon
	}
	switch kind {
	case "character", "world", "timeline":
		return s.CanonStore.CreateCanon(ctx, actor, ipID, kind, title, content)
	default:
		return domain.Canon{}, ErrInvalidCanon
	}
}

// CreateCanonVersion saves a separate draft while preserving earlier content.
func (s *Canons) CreateCanonVersion(ctx context.Context, actor domain.WorkspaceActor, ipID, canonID, content string) (domain.CanonVersion, error) {
	if strings.TrimSpace(content) == "" {
		return domain.CanonVersion{}, ErrInvalidCanon
	}
	return s.CanonStore.CreateCanonVersion(ctx, actor, ipID, canonID, content)
}
