package query

import (
	"context"
	"fmt"

	"github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Page sizes for UI table lists (ADR-0009).
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// UsersStore is the persistence the user list needs.
type UsersStore interface {
	// ListUsers returns a page of the Organization's users, ordered by display name, and the total.
	ListUsers(ctx context.Context, orgID string, limit, offset int) ([]domain.User, int, error)
}

// UserPage is one page of users.
type UserPage struct {
	Items    []domain.User
	Page     int
	PageSize int
	Total    int
}

// ListUsers lists the Organization's users for the Users page.
type ListUsers struct{ Store UsersStore }

// Handle requires an Admin. page is 1-based and pageSize 1..MaxPageSize; nil means the default (1 and
// DefaultPageSize). Errors: domain.InvalidFieldError, auth errors.
func (q ListUsers) Handle(ctx context.Context, page, pageSize *int) (UserPage, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return UserPage{}, err
	}
	pg, size := 1, DefaultPageSize
	if page != nil {
		pg = *page
	}
	if pageSize != nil {
		size = *pageSize
	}
	if pg < 1 {
		return UserPage{}, domain.InvalidFieldError{Field: "/page", Reason: "Page starts at 1."}
	}
	if size < 1 || size > MaxPageSize {
		return UserPage{}, domain.InvalidFieldError{
			Field:  "/pageSize",
			Reason: fmt.Sprintf("Use a page size from 1 to %d.", MaxPageSize),
		}
	}
	items, total, err := q.Store.ListUsers(ctx, p.OrgID, size, (pg-1)*size)
	if err != nil {
		return UserPage{}, err
	}
	return UserPage{Items: items, Page: pg, PageSize: size, Total: total}, nil
}

// NamesStore reads display names (implemented by adapters/postgres).
type NamesStore interface {
	UserNames(ctx context.Context, orgID string, ids []string) (map[string]string, error)
}

// UserNames returns display names of users of an Organization, for other contexts that show authors
// (ADR-0007: contexts talk through app interfaces). Callers pass the Organization from their own session.
type UserNames struct{ Store NamesStore }

// Handle returns id → display name; unknown ids are left out.
func (q UserNames) Handle(ctx context.Context, orgID string, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	return q.Store.UserNames(ctx, orgID, ids)
}
