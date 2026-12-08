package command

import (
	"context"
	"slices"
	"strings"

	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// ViewStore is the persistence CreateUnifiedView needs (adapters/postgres).
type ViewStore interface {
	FolderExists(ctx context.Context, orgID, id string) (bool, error)
	// UsableQueries returns which of these Queries exist in the Organization and are not deleted.
	UsableQueries(ctx context.Context, orgID string, ids []string) ([]string, error)
	// CreateUnifiedView stores the view and its members in one transaction and returns its id.
	CreateUnifiedView(ctx context.Context, orgID, authorID string, v domain.NewUnifiedView) (string, error)
}

// CreateUnifiedView creates a Unified view (docs/PRODUCT.md: Unified view). Analysts and Admins; the signed-in user
// is the author. Its members' existing Observables count as already seen. It costs no quota.
type CreateUnifiedView struct{ Store ViewStore }

// Handle returns the new view's id. Errors: domain.InvalidFieldError, auth.ErrForbidden.
func (c CreateUnifiedView) Handle(ctx context.Context, v domain.NewUnifiedView) (string, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return "", err
	}
	if v, err = domain.CheckNewUnifiedView(v); err != nil {
		return "", err
	}
	if v.FolderID != "" {
		ok, err := c.Store.FolderExists(ctx, p.OrgID, v.FolderID)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", domain.InvalidFieldError{Field: "/folderId", Reason: "No such Folder."}
		}
	}
	usable, err := c.Store.UsableQueries(ctx, p.OrgID, v.QueryIDs)
	if err != nil {
		return "", err
	}
	if len(usable) != len(v.QueryIDs) {
		return "", domain.InvalidFieldError{Field: "/queryIds", Reason: "Some of these Queries do not exist (anymore)."}
	}
	return c.Store.CreateUnifiedView(ctx, p.OrgID, p.UserID, v)
}

// ViewEditor is the persistence for changing Unified views (adapters/postgres).
type ViewEditor interface {
	ViewStore
	// UnifiedView returns one view with its members; domain.ErrNotFound when there is none.
	UnifiedView(ctx context.Context, orgID, id string) (domain.UnifiedView, error)
	// UpdateUnifiedView saves the view's name, description and Folder if it still has the version;
	// domain.ErrVersionMismatch otherwise.
	UpdateUnifiedView(ctx context.Context, v domain.UnifiedView, version string) error
	// AddViewMembers adds Queries (members it already has stay as they are); domain.InvalidFieldError over 50.
	AddViewMembers(ctx context.Context, orgID, id, by string, queryIDs []string) error
	// RemoveViewMember: domain.ErrTooFewMembers below 2, domain.ErrNotFound when the Query is not a member.
	RemoveViewMember(ctx context.Context, orgID, id, queryID string) error
	DeleteUnifiedView(ctx context.Context, orgID, id string) error
}

// mayChangeView loads the view and checks that the signed-in user is its author or an Admin (docs/PRODUCT.md:
// Unified view). Errors: domain.ErrNotFound, auth.ErrForbidden.
func mayChangeView(ctx context.Context, store ViewEditor, id string) (auth.Principal, domain.UnifiedView, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return p, domain.UnifiedView{}, err
	}
	v, err := store.UnifiedView(ctx, p.OrgID, id)
	if err != nil {
		return p, v, err
	}
	if p.Role != auth.RoleAdmin && v.AuthorID != p.UserID {
		return p, v, auth.ErrForbidden
	}
	return p, v, nil
}

// UpdateUnifiedView renames a Unified view, changes its description or moves it to another Folder (ETag / If-Match,
// ADR-0009).
type UpdateUnifiedView struct{ Store ViewEditor }

// Handle errors: domain.ErrNotFound, auth.ErrForbidden, domain.InvalidFieldError, domain.ErrVersionMismatch.
func (u UpdateUnifiedView) Handle(ctx context.Context, id, version string, c domain.ViewChange) error {
	p, v, err := mayChangeView(ctx, u.Store, id)
	if err != nil {
		return err
	}
	changed, err := c.Apply(v)
	if err != nil {
		return err
	}
	if changed.FolderID != "" && changed.FolderID != v.FolderID {
		ok, err := u.Store.FolderExists(ctx, p.OrgID, changed.FolderID)
		if err != nil {
			return err
		}
		if !ok {
			return domain.InvalidFieldError{Field: "/folderId", Reason: "No such Folder."}
		}
	}
	return u.Store.UpdateUnifiedView(ctx, changed, version)
}

// AddViewMembers adds Queries to a Unified view: of the Organization, not deleted, not members yet, up to 50 in
// all. Their existing Observables count as already seen in the view (docs/PRODUCT.md: Unified view).
type AddViewMembers struct{ Store ViewEditor }

// Handle errors: domain.ErrNotFound, auth.ErrForbidden, domain.InvalidFieldError.
func (a AddViewMembers) Handle(ctx context.Context, id string, queryIDs []string) error {
	p, v, err := mayChangeView(ctx, a.Store, id)
	if err != nil {
		return err
	}
	var add []string
	for _, q := range queryIDs {
		q = strings.TrimSpace(q)
		member := slices.ContainsFunc(v.Members, func(m domain.ViewMember) bool { return m.QueryID == q })
		isNew := q != "" && !member && !slices.Contains(add, q)
		if isNew {
			add = append(add, q)
		}
	}
	if len(add) == 0 {
		return domain.InvalidFieldError{Field: "/queryIds", Reason: "These Queries are already in this view."}
	}
	usable, err := a.Store.UsableQueries(ctx, p.OrgID, add)
	if err != nil {
		return err
	}
	if len(usable) != len(add) {
		return domain.InvalidFieldError{Field: "/queryIds", Reason: "Some of these Queries do not exist (anymore)."}
	}
	return a.Store.AddViewMembers(ctx, p.OrgID, v.ID, p.UserID, add)
}

// RemoveViewMember takes a Query out of a Unified view (the Query keeps running); not below 2 members.
type RemoveViewMember struct{ Store ViewEditor }

// Handle errors: domain.ErrNotFound, auth.ErrForbidden, domain.ErrTooFewMembers.
func (r RemoveViewMember) Handle(ctx context.Context, id, queryID string) error {
	p, v, err := mayChangeView(ctx, r.Store, id)
	if err != nil {
		return err
	}
	return r.Store.RemoveViewMember(ctx, p.OrgID, v.ID, queryID)
}

// DeleteUnifiedView deletes a Unified view: only the view and its membership; the Queries and their data stay. It
// cannot be restored.
type DeleteUnifiedView struct{ Store ViewEditor }

// Handle errors: domain.ErrNotFound, auth.ErrForbidden.
func (d DeleteUnifiedView) Handle(ctx context.Context, id string) error {
	p, v, err := mayChangeView(ctx, d.Store, id)
	if err != nil {
		return err
	}
	return d.Store.DeleteUnifiedView(ctx, p.OrgID, v.ID)
}
