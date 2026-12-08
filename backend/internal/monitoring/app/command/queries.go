// Package command holds the monitoring context's state-changing use cases: creating and changing Queries,
// creating Folders, and moving Runs through their lifecycle.
package command

import (
	"context"
	"time"

	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Store is the persistence the commands need (implemented by adapters/postgres).
type Store interface {
	// CreateQuery stores a new Query and returns it with id and times.
	CreateQuery(ctx context.Context, q domain.Query) (domain.Query, error)
	FolderExists(ctx context.Context, orgID, id string) (bool, error)
	// CreateFolder returns domain.ErrFolderNameTaken when the parent already has a Folder with that name.
	CreateFolder(ctx context.Context, f domain.Folder, createdBy string) (domain.Folder, error)
}

// CreateQuery saves a new Query by the signed-in user (docs/PRODUCT.md: Query).
type CreateQuery struct{ Store Store }

// Handle requires an Analyst or Admin (Viewers only read). Errors: domain.InvalidFieldError.
func (c CreateQuery) Handle(ctx context.Context, q domain.Query) (domain.Query, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return domain.Query{}, err
	}
	q, err = domain.CheckNewQuery(q)
	if err != nil {
		return domain.Query{}, err
	}
	if q.FolderID != "" {
		ok, err := c.Store.FolderExists(ctx, p.OrgID, q.FolderID)
		if err != nil {
			return domain.Query{}, err
		}
		if !ok {
			return domain.Query{}, domain.InvalidFieldError{Field: "/folderId", Reason: "No such Folder."}
		}
	}
	q.OrgID, q.AuthorID = p.OrgID, p.UserID
	return c.Store.CreateQuery(ctx, q)
}

// CreateFolder adds an Organization-wide Folder, at the top level or inside another one.
type CreateFolder struct{ Store Store }

// Handle requires an Analyst or Admin. Errors: domain.InvalidFieldError, domain.ErrFolderNameTaken.
func (c CreateFolder) Handle(ctx context.Context, name, parentID string) (domain.Folder, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return domain.Folder{}, err
	}
	name, err = domain.CheckFolderName(name)
	if err != nil {
		return domain.Folder{}, err
	}
	if parentID != "" {
		ok, err := c.Store.FolderExists(ctx, p.OrgID, parentID)
		if err != nil {
			return domain.Folder{}, err
		}
		if !ok {
			return domain.Folder{}, domain.InvalidFieldError{Field: "/parentId", Reason: "No such Folder."}
		}
	}
	return c.Store.CreateFolder(ctx, domain.Folder{OrgID: p.OrgID, ParentID: parentID, Name: name}, p.UserID)
}

// QueryEditor is the persistence UpdateQuery needs (adapters/postgres).
type QueryEditor interface {
	Query(ctx context.Context, orgID, id string) (domain.Query, error)
	FolderExists(ctx context.Context, orgID, id string) (bool, error)
	// UpdateQuery stores q if the Query still has the given version (domain.ErrVersionMismatch otherwise)
	// and returns it with its new version.
	UpdateQuery(ctx context.Context, q domain.Query, version string) (domain.Query, error)
}

// UpdateQuery changes a Query (docs/PRODUCT.md: Query; ADR-0010: Admins any Query, Analysts their own).
type UpdateQuery struct {
	Store QueryEditor
	Now   func() time.Time
}

// Handle changes the Query if version is its current one. Errors: domain.ErrNotFound, auth.ErrForbidden,
// domain.ErrVersionMismatch, domain.InvalidFieldError.
func (u UpdateQuery) Handle(ctx context.Context, id, version string, c domain.QueryChange) (domain.Query, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return domain.Query{}, err
	}
	q, err := u.Store.Query(ctx, p.OrgID, id)
	if err != nil {
		return domain.Query{}, err
	}
	if err := CanChange(p, q); err != nil {
		return domain.Query{}, err
	}
	if version != q.Version() {
		return domain.Query{}, domain.ErrVersionMismatch
	}
	changed, err := domain.ApplyChange(q, c, u.Now())
	if err != nil {
		return domain.Query{}, err
	}
	if c.FolderID != nil && changed.FolderID != "" && changed.FolderID != q.FolderID {
		ok, err := u.Store.FolderExists(ctx, p.OrgID, changed.FolderID)
		if err != nil {
			return domain.Query{}, err
		}
		if !ok {
			return domain.Query{}, domain.InvalidFieldError{Field: "/folderId", Reason: "No such Folder."}
		}
	}
	return u.Store.UpdateQuery(ctx, changed, version)
}

// CanChange says whether the signed-in user may change or run a Query: Admins any, Analysts their own
// (ADR-0010). Viewers never.
func CanChange(p auth.Principal, q domain.Query) error {
	switch {
	case p.Role == auth.RoleAdmin:
		return nil
	case p.Role == auth.RoleAnalyst && q.AuthorID == p.UserID:
		return nil
	}
	return auth.ErrForbidden
}

// QueryDeleter soft-deletes Queries (adapters/postgres).
type QueryDeleter interface {
	Query(ctx context.Context, orgID, id string) (domain.Query, error)
	// DeleteQuery pauses the Query and marks it deleted, and queues the removal of the Query from the
	// Organization's Observable rows; domain.ErrNotFound when there is no such Query.
	DeleteQuery(ctx context.Context, orgID, id, by string) error
}

// DeleteQuery deletes a Query (docs/PRODUCT.md: Query): a soft delete. The Query is paused and leaves every list; its
// Observables stay in the Observables overview, and its Runs, Alert rules, Events and False positive marks stay stored.
// Its author and Admins may delete it (CanChange).
type DeleteQuery struct{ Store QueryDeleter }

// Handle errors: domain.ErrNotFound, auth.ErrForbidden.
func (d DeleteQuery) Handle(ctx context.Context, id string) error {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return err
	}
	q, err := d.Store.Query(ctx, p.OrgID, id)
	if err != nil {
		return err
	}
	if err := CanChange(p, q); err != nil {
		return err
	}
	return d.Store.DeleteQuery(ctx, p.OrgID, q.ID, p.UserID)
}
