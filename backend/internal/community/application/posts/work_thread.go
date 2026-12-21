package posts

import (
	"context"
	"strings"

	"github.com/StephenQiu30/apelles/backend/internal/community/domain/posts"
)

// WorkPublished verifies the live release and rights in the production module.
type WorkPublished func(context.Context, string) (bool, error)

// WorkThreads applies the publication boundary to existing community entry points,
// including direct post reads used by comments, notifications, reports and reactions.
type WorkThreads struct {
	Store
	Published WorkPublished
}

func (w WorkThreads) check(ctx context.Context, scope posts.PostScope, id string) error {
	if scope != posts.ScopeWork {
		return nil
	}
	if strings.TrimSpace(id) == "" || w.Published == nil {
		return posts.ErrPostNotFound
	}
	ok, err := w.Published(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return posts.ErrPostNotFound
	}
	return nil
}
func (w WorkThreads) CreatePost(ctx context.Context, in posts.CreatePostInput) (*posts.Post, error) {
	if err := w.check(ctx, in.Scope, in.WorkID); err != nil {
		return nil, err
	}
	post, err := w.Store.CreatePost(ctx, in)
	if err != nil {
		return nil, err
	}
	// Reusing an author request ID in another work must never adopt the old post.
	if post.WorkID != in.WorkID {
		return nil, posts.ErrVersionConflict
	}
	if post.Scope == posts.ScopeWork {
		switch post.Status {
		case posts.StatusHidden:
			return nil, posts.ErrPostHidden
		case posts.StatusDeleted:
			return nil, posts.ErrPostDeleted
		}
	}
	return post, nil
}
func (w WorkThreads) GetPost(ctx context.Context, id string) (*posts.Post, error) {
	p, err := w.Store.GetPost(ctx, id)
	if err != nil {
		return nil, err
	}
	if err = w.check(ctx, p.Scope, p.WorkID); err != nil {
		return nil, err
	}
	return p, nil
}
func (w WorkThreads) ListPosts(ctx context.Context, filter posts.ListPostsFilter) ([]*posts.Post, int, error) {
	if err := w.check(ctx, filter.Scope, filter.WorkID); err != nil {
		return nil, 0, err
	}
	return w.Store.ListPosts(ctx, filter)
}

// Validate the idempotent result as well as the requested parent: a retried
// comment must belong to this post and remain visible after moderation.
func (w WorkThreads) CreateComment(ctx context.Context, in posts.CreateCommentInput) (*posts.Comment, string, error) {
	c, recipient, err := w.Store.CreateComment(ctx, in)
	if err != nil {
		return nil, "", err
	}
	if c.PostID != in.PostID || c.ParentCommentID != in.ParentCommentID {
		return nil, "", posts.ErrVersionConflict
	}
	if c.Status != posts.StatusPublished {
		return nil, "", posts.ErrCommentNotFound
	}
	return c, recipient, nil
}
