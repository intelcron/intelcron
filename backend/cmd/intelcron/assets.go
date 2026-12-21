package main

import (
	"context"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/jackc/pgx/v5/pgxpool"

	alertingch "github.com/intelcron/intelcron/internal/alerting/adapters/clickhouse"
	alertingpg "github.com/intelcron/intelcron/internal/alerting/adapters/postgres"
	alertingcmd "github.com/intelcron/intelcron/internal/alerting/app/command"
	alertingquery "github.com/intelcron/intelcron/internal/alerting/app/query"
	alertingdomain "github.com/intelcron/intelcron/internal/alerting/domain"
	intelch "github.com/intelcron/intelcron/internal/intel/adapters/clickhouse"
	intelpg "github.com/intelcron/intelcron/internal/intel/adapters/postgres"
	intelquery "github.com/intelcron/intelcron/internal/intel/app/query"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// assetMatcher adapts alerting's MatchNewObservables to intel's AssetMatcher (ADR-0007, ADR-0021): the extract step
// matches the Observables new to the Organization.
type assetMatcher struct {
	c alertingcmd.MatchNewObservables
}

// MatchNew implements intel's AssetMatcher.
func (a assetMatcher) MatchNew(
	ctx context.Context,
	orgID string,
	version time.Time,
	observables []inteldomain.Observable,
) error {
	refs := make([]alertingdomain.ObservableRef, len(observables))
	for i, o := range observables {
		refs[i] = alertingdomain.ObservableRef{Type: string(o.Type), Value: o.Value}
	}
	return a.c.Handle(ctx, orgID, version, refs)
}

// matchableObservables adapts intel's ScanOrgObservables to alerting's MatchableObservables: the Organization's IP,
// domain and URL Observables for a rescan.
type matchableObservables struct{ q intelquery.ScanOrgObservables }

// EachMatchable implements alerting's MatchableObservables.
func (m matchableObservables) EachMatchable(
	ctx context.Context,
	orgID string,
	each func(alertingdomain.ObservableRef) error,
) error {
	types := make([]inteldomain.ObservableType, len(alertingdomain.MatchableTypes))
	for i, t := range alertingdomain.MatchableTypes {
		types[i] = inteldomain.ObservableType(t)
	}
	return m.q.Handle(ctx, orgID, types, func(o inteldomain.Observable) error {
		return each(alertingdomain.ObservableRef{Type: string(o.Type), Value: o.Value})
	})
}

// assetMatching is the Asset matching of a worker process (ADR-0021): one Matcher cache shared by the extract step
// and the rescan job.
type assetMatching struct {
	matchNew alertingcmd.MatchNewObservables
	rematch  alertingcmd.RematchAssets
}

// newAssetMatching wires matching new Observables and rescans; the lock is intel's Organization lock, which the
// extract step holds while it adds Observables.
func newAssetMatching(pool *pgxpool.Pool, ch driver.Conn, inserter jobs.TxInserter) assetMatching {
	assets := alertingpg.NewAssets(pool, inserter)
	matchers := alertingcmd.NewMatchers(assets)
	store := alertingch.NewAssetMatches(ch)
	return assetMatching{
		matchNew: alertingcmd.MatchNewObservables{Matchers: matchers, Store: store},
		rematch: alertingcmd.RematchAssets{
			Matchers:    matchers,
			Generations: assets,
			Store:       store,
			Lock:        intelpg.NewOrgLocks(pool),
			Observables: matchableObservables{intelquery.ScanOrgObservables{Store: intelch.NewOrgObservables(ch)}},
		},
	}
}

// observableAssets adapts alerting's MatchingAssets to intel's ObservableAssets (ADR-0007): the side panel's Matching
// Assets.
type observableAssets struct {
	q alertingquery.MatchingAssets
}

// newObservableAssets reads the stored matches from ClickHouse and the Assets from PostgreSQL.
func newObservableAssets(pool *pgxpool.Pool, ch driver.Conn) observableAssets {
	return observableAssets{alertingquery.MatchingAssets{
		Matches: alertingch.NewAssetMatches(ch),
		Store:   alertingpg.New(pool),
	}}
}

// MatchingAssets implements intel's ObservableAssets.
func (a observableAssets) MatchingAssets(
	ctx context.Context,
	orgID string,
	o inteldomain.Observable,
) ([]inteldomain.MatchingAsset, error) {
	assets, err := a.q.Handle(ctx, orgID, string(o.Type), o.Value)
	if err != nil {
		return nil, err
	}
	out := make([]inteldomain.MatchingAsset, len(assets))
	for i, x := range assets {
		out[i] = inteldomain.MatchingAsset{
			ID: x.ID, Type: string(x.Type), Value: x.Value, Organization: x.Organization, Silenced: x.Silenced,
		}
	}
	return out, nil
}

// assetDirectory adapts alerting's AssetLookup to intel's AssetDirectory (ADR-0007): the Assets tabs.
type assetDirectory struct {
	q alertingquery.AssetLookup
}

// AssetsByIDs implements intel's AssetDirectory.
func (a assetDirectory) AssetsByIDs(
	ctx context.Context,
	orgID string,
	ids []string,
) (map[string]inteldomain.MatchingAsset, error) {
	assets, err := a.q.ByIDs(ctx, orgID, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]inteldomain.MatchingAsset, len(assets))
	for _, x := range assets {
		out[x.ID] = inteldomain.MatchingAsset{
			ID: x.ID, Type: string(x.Type), Value: x.Value, Organization: x.Organization, Silenced: x.Silenced,
		}
	}
	return out, nil
}

// CountAssets implements intel's AssetDirectory.
func (a assetDirectory) CountAssets(ctx context.Context, orgID string) (int, error) {
	return a.q.Count(ctx, orgID)
}
