package application

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

// ErrInvalidTitle indicates an empty or overlong project name.
var ErrInvalidTitle = errors.New("invalid IP title")

// ProjectStore reads and mutates projects within the actor's active memberships.
type ProjectStore interface {
	List(context.Context, domain.WorkspaceActor) ([]domain.IP, error)
	Create(context.Context, domain.WorkspaceActor, string) (domain.IP, error)
	Get(context.Context, domain.WorkspaceActor, string) (domain.IP, error)
	Candidates(context.Context, domain.WorkspaceActor, string) ([]domain.Candidate, error)
	SetMember(context.Context, domain.WorkspaceActor, string, string, bool) error
}

// Projects manages IPs owned and shared inside a workspace.
type Projects struct {
	ProjectStore
	names func(context.Context, []string) (map[string]string, error)
}

// NewProjects builds the IP service from its store and identity directory.
func NewProjects(store ProjectStore, names func(context.Context, []string) (map[string]string, error)) *Projects {
	return &Projects{ProjectStore: store, names: names}
}

// Create restricts project creation to workspace owners.
func (p *Projects) Create(ctx context.Context, actor domain.WorkspaceActor, title string) (domain.IP, error) {
	if actor.Role != "owner" {
		return domain.IP{}, domain.ErrMembershipNotFound
	}
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > 120 {
		return domain.IP{}, ErrInvalidTitle
	}
	return p.ProjectStore.Create(ctx, actor, title)
}

// Detail includes the active workspace roster only for the project owner.
func (p *Projects) Detail(ctx context.Context, actor domain.WorkspaceActor, id string) (domain.IP, []domain.Candidate, error) {
	ip, err := p.Get(ctx, actor, id)
	if err != nil || ip.Role != "owner" {
		return ip, nil, err
	}
	members, err := p.Candidates(ctx, actor, id)
	if err != nil || len(members) == 0 {
		return ip, members, err
	}
	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = m.UserID
	}
	names, err := p.names(ctx, ids)
	if err != nil {
		return domain.IP{}, nil, err
	}
	for i := range members {
		members[i].Name = names[members[i].UserID]
	}
	return ip, members, nil
}
