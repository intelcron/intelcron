package command

import (
	"context"
	"fmt"
	"io"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// AssetStore is the persistence of Assets (adapters/postgres).
type AssetStore interface {
	Asset(ctx context.Context, orgID, id string) (domain.Asset, error)
	// CreateAsset returns domain.ErrAssetExists for a type and value the Organization already has.
	CreateAsset(ctx context.Context, a domain.Asset, userID string) (domain.Asset, error)
	// UpdateAsset returns domain.ErrAssetExists for a type and value another Asset has.
	UpdateAsset(ctx context.Context, a domain.Asset, userID string) (domain.Asset, error)
	// DeleteAssets deletes the Assets with these ids and returns how many there were.
	DeleteAssets(ctx context.Context, orgID string, ids []string) (int, error)
	// SilenceAssets sets silenced on the Assets with these ids and returns how many changed.
	SilenceAssets(ctx context.Context, orgID, userID string, ids []string, silenced bool) (int, error)
	// ImportAssets adds the Assets whose type and value are new and updates the others, all or nothing.
	ImportAssets(ctx context.Context, orgID, userID string, assets []domain.Asset) (domain.AssetImportResult, error)
}

// Analysts and Admins manage every Asset of the Organization; Viewers only read them (docs/PRODUCT.md: Asset).
var assetManagers = []auth.Role{auth.RoleAdmin, auth.RoleAnalyst}

// CreateAsset adds an Asset to the Organization. Analysts and Admins.
type CreateAsset struct{ Store AssetStore }

// Handle errors: auth.ErrForbidden, domain.InvalidFieldError, domain.ErrAssetExists.
func (c CreateAsset) Handle(ctx context.Context, a domain.Asset) (domain.Asset, error) {
	p, err := auth.RequireRole(ctx, assetManagers...)
	if err != nil {
		return domain.Asset{}, err
	}
	a, err = domain.CheckAsset(a)
	if err != nil {
		return domain.Asset{}, err
	}
	a.OrgID = p.OrgID
	return c.Store.CreateAsset(ctx, a, p.UserID)
}

// UpdateAsset changes an Asset. Analysts and Admins, any Asset.
type UpdateAsset struct{ Store AssetStore }

// Handle errors: auth.ErrForbidden, domain.ErrNotFound, domain.InvalidFieldError, domain.ErrAssetExists.
func (u UpdateAsset) Handle(ctx context.Context, id string, change domain.AssetChange) (domain.Asset, error) {
	p, err := auth.RequireRole(ctx, assetManagers...)
	if err != nil {
		return domain.Asset{}, err
	}
	a, err := u.Store.Asset(ctx, p.OrgID, id)
	if err != nil {
		return domain.Asset{}, err
	}
	a, err = domain.ApplyAssetChange(a, change)
	if err != nil {
		return domain.Asset{}, err
	}
	return u.Store.UpdateAsset(ctx, a, p.UserID)
}

// DeleteAsset deletes one Asset, permanently. Analysts and Admins.
type DeleteAsset struct{ Store AssetStore }

// Handle errors: auth.ErrForbidden, domain.ErrNotFound.
func (d DeleteAsset) Handle(ctx context.Context, id string) error {
	p, err := auth.RequireRole(ctx, assetManagers...)
	if err != nil {
		return err
	}
	n, err := d.Store.DeleteAssets(ctx, p.OrgID, []string{id})
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// BulkAssets deletes, silences or unsilences several Assets at once. Analysts and Admins.
type BulkAssets struct{ Store AssetStore }

// Handle returns how many Assets changed (unknown ids, and Assets already in that state, are skipped). Errors:
// auth.ErrForbidden, domain.InvalidFieldError.
func (b BulkAssets) Handle(ctx context.Context, action domain.AssetBulkAction, ids []string) (int, error) {
	p, err := auth.RequireRole(ctx, assetManagers...)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 || len(ids) > domain.MaxAssetBulk {
		return 0, domain.InvalidFieldError{
			Field:  "/ids",
			Reason: fmt.Sprintf("Choose 1 to %d Assets.", domain.MaxAssetBulk),
		}
	}
	switch action {
	case domain.BulkDelete:
		return b.Store.DeleteAssets(ctx, p.OrgID, ids)
	case domain.BulkSilence, domain.BulkUnsilence:
		return b.Store.SilenceAssets(ctx, p.OrgID, p.UserID, ids, action == domain.BulkSilence)
	default:
		return 0, domain.InvalidFieldError{Field: "/action", Reason: "Choose delete, silence or unsilence."}
	}
}

// ImportAssets adds and updates Assets from an uploaded CSV (docs/PRODUCT.md: Asset): never deletes, and refuses the
// whole file when any line is invalid. Analysts and Admins.
type ImportAssets struct{ Store AssetStore }

// Handle errors: auth.ErrForbidden, domain.AssetImportError.
func (i ImportAssets) Handle(ctx context.Context, csv io.Reader) (domain.AssetImportResult, error) {
	p, err := auth.RequireRole(ctx, assetManagers...)
	if err != nil {
		return domain.AssetImportResult{}, err
	}
	assets, err := domain.ParseAssetCSV(csv)
	if err != nil {
		return domain.AssetImportResult{}, err
	}
	return i.Store.ImportAssets(ctx, p.OrgID, p.UserID, assets)
}
