package query_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// TestListOrgObservablesSearchNeedsOneType: a search in the Observables overview always has exactly one type, so the
// request fails before reading anything when it has none or several.
func TestListOrgObservablesSearchNeedsOneType(t *testing.T) {
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{UserID: "u", OrgID: "org", Role: auth.RoleViewer})
	list := query.ListOrgObservables{Now: time.Now} // no store: validation fails first
	for name, r := range map[string]query.OrgObservableRequest{
		"no type":     {Q: "198.51"},
		"two types":   {Q: "198.51", Types: "ip,domain"},
		"empty types": {Q: "198.51", Types: ","},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := list.Handle(ctx, r)
			var invalid domain.InvalidFieldError
			if !errors.As(err, &invalid) || invalid.Field != "/type" {
				t.Errorf("Handle(%+v) = %v, want InvalidFieldError at /type", r, err)
			}
		})
	}
}
