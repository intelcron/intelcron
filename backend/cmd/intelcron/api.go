package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/jackc/pgx/v5/pgxpool"

	alertingch "github.com/intelcron/intelcron/internal/alerting/adapters/clickhouse"
	"github.com/intelcron/intelcron/internal/alerting/adapters/notify"
	alertingpg "github.com/intelcron/intelcron/internal/alerting/adapters/postgres"
	alertingcmd "github.com/intelcron/intelcron/internal/alerting/app/command"
	alertingquery "github.com/intelcron/intelcron/internal/alerting/app/query"
	alertingdomain "github.com/intelcron/intelcron/internal/alerting/domain"
	alertingports "github.com/intelcron/intelcron/internal/alerting/ports"
	collectionpg "github.com/intelcron/intelcron/internal/collection/adapters/postgres"
	collectioncmd "github.com/intelcron/intelcron/internal/collection/app/command"
	collectionquery "github.com/intelcron/intelcron/internal/collection/app/query"
	collectiondomain "github.com/intelcron/intelcron/internal/collection/domain"
	collectionports "github.com/intelcron/intelcron/internal/collection/ports"
	"github.com/intelcron/intelcron/internal/identity/adapters/oidc"
	"github.com/intelcron/intelcron/internal/identity/adapters/password"
	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/app/query"
	identityports "github.com/intelcron/intelcron/internal/identity/ports"
	intelch "github.com/intelcron/intelcron/internal/intel/adapters/clickhouse"
	intelpg "github.com/intelcron/intelcron/internal/intel/adapters/postgres"
	intelcmd "github.com/intelcron/intelcron/internal/intel/app/command"
	intelquery "github.com/intelcron/intelcron/internal/intel/app/query"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
	intelports "github.com/intelcron/intelcron/internal/intel/ports"
	monitoringpg "github.com/intelcron/intelcron/internal/monitoring/adapters/postgres"
	monitoringcmd "github.com/intelcron/intelcron/internal/monitoring/app/command"
	monitoringquery "github.com/intelcron/intelcron/internal/monitoring/app/query"
	monitoringdomain "github.com/intelcron/intelcron/internal/monitoring/domain"
	monitoringports "github.com/intelcron/intelcron/internal/monitoring/ports"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/httpapi"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
	"github.com/intelcron/intelcron/internal/platform/jobs"
	"github.com/intelcron/intelcron/internal/platform/secrets"
)

// Aliases give each embedded port its own field name.
type (
	alertingHTTP   = alertingports.HTTP
	collectionHTTP = collectionports.HTTP
	identityHTTP   = identityports.HTTP
	intelHTTP      = intelports.HTTP
	monitoringHTTP = monitoringports.HTTP
)

// api composes every bounded context's HTTP port into the one interface oapi-codegen generates.
// Composition lives here, not in platform, so platform never imports a context (ADR-0007).
type api struct {
	alertingHTTP
	collectionHTTP
	identityHTTP
	intelHTTP
	monitoringHTTP
}

var _ gen.StrictServerInterface = api{}

// publicOperations need no session: the operations the spec marks `security: []`, by their Go names
// (TestPublicOperationsMatchSpec keeps this list and the spec in step).
var publicOperations = map[string]bool{
	"CreateSession":         true,
	"CompletePasswordSetup": true,
	"GetAuthConfig":         true,
	"StartSsoSignIn":        true,
	"CompleteSsoSignIn":     true,
}

// newIdentity wires the identity context's HTTP port.
func newIdentity(
	ctx context.Context,
	pool *pgxpool.Pool,
	cfg config.Config,
	log *slog.Logger,
) (identityports.HTTP, error) {
	store := identitypg.New(pool)
	hasher := password.New()
	// A real Argon2id hash, verified when an email is unknown, so sign-in takes about as long either way.
	dummy, err := hasher.Hash(ctx, "dummy password for unknown users")
	if err != nil {
		return identityports.HTTP{}, err
	}
	var sso identityports.SSO
	if cfg.OIDC.Enabled() {
		idp := oidc.New(oidc.Config{
			Issuer: cfg.OIDC.Issuer, ClientID: cfg.OIDC.ClientID, ClientSecret: cfg.OIDC.ClientSecret,
			Scopes: cfg.OIDC.Scopes, RedirectURL: cfg.PublicURL + "/api/v1/sessions/oidc/callback",
		})
		sso = identityports.SSO{
			Enabled: true,
			Name:    cfg.OIDC.Name,
			Start:   command.StartSSO{Store: store, IDP: idp, Now: time.Now},
			Complete: command.CompleteSSO{
				Store: store, SSO: store, IDP: idp, Now: time.Now, TrustEmail: cfg.OIDC.TrustEmail,
			},
		}
	}
	return identityports.HTTP{
		SignIn: command.SignIn{
			Store:      store,
			Hasher:     hasher,
			Now:        time.Now,
			DummyHash:  dummy,
			AdminsOnly: cfg.LocalSignIn == "admins",
		},
		SignOut:             command.SignOut{Store: store},
		SetPassword:         command.CompletePasswordSetup{Store: store, Hasher: hasher},
		Me:                  query.Me{Store: store},
		AuthenticateSession: query.Authenticate{Store: store, Now: time.Now},
		Users:               query.ListUsers{Store: store},
		Invite:              command.InviteUser{Store: store, Now: time.Now},
		Change:              command.ChangeUser{Store: store},
		NewSetupLink:        command.CreateSetupLink{Store: store, Now: time.Now},
		SecureCookies:       cfg.SecureCookies,
		TrustedProxies:      cfg.TrustedProxies,
		PublicURL:           cfg.PublicURL,
		AppName:             cfg.AppName,
		SSO:                 sso,
		Log:                 log,
	}, nil
}

// queryCounts adapts monitoring's CountQueriesByConnector to collection's QueryCounts (ADR-0007).
type queryCounts struct {
	q monitoringquery.CountQueriesByConnector
}

// QueryCountsByConnector implements collection's QueryCounts: the Connectors page's Query counts.
func (c queryCounts) QueryCountsByConnector(
	ctx context.Context,
) (map[collectiondomain.ConnectorID]collectionquery.QueryCount, error) {
	counts, err := c.q.Handle(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[collectiondomain.ConnectorID]collectionquery.QueryCount, len(counts))
	for id, n := range counts {
		out[collectiondomain.ConnectorID(id)] = collectionquery.QueryCount{Total: n.Total, Active: n.Active}
	}
	return out, nil
}

// newCollection wires the collection context's HTTP port. Organization API keys may come from environment
// variables (e.g. SHODAN_API_KEY); keys entered in the UI need INTELCRON_SECRET_KEY.
func newCollection(pool *pgxpool.Pool, cfg config.Config, log *slog.Logger) (collectionports.HTTP, error) {
	store := collectionpg.New(pool)
	var cipher collectioncmd.Cipher
	if len(cfg.SecretKey) > 0 {
		box, err := secrets.New(cfg.SecretKey)
		if err != nil {
			return collectionports.HTTP{}, err
		}
		cipher = box // only a non-nil *Box: a nil pointer in the interface would look like "storage on"
	}
	resolver := collectionquery.ResolveAPIKey{Store: store, Env: os.Getenv}
	platforms := newConnectors(cfg, log)
	checkers := platforms.keyCheckers()
	if box, ok := cipher.(*secrets.Box); ok {
		resolver.Opener = box
	}
	return collectionports.HTTP{
		ListConnectorsQuery: collectionquery.ListConnectors{
			Store:   store,
			Queries: queryCounts{monitoringquery.CountQueriesByConnector{Store: monitoringpg.New(pool)}},
			Env:     os.Getenv,
		},
		CheckKey: collectionquery.CheckAPIKey{Resolve: resolver, Checkers: checkers},
		TestSearch: collectioncmd.TestSearch{
			Store:       store,
			Usage:       store,
			Keys:        resolver,
			Limiter:     collectionpg.NewLimiter(pool),
			Searchers:   platforms.searchers(),
			Checkers:    checkers,
			Observables: observableCounter{intelquery.ExtractObservables{Extractors: platforms.extractors()}},
			Now:         time.Now,
		},
		SetEnabled:   collectioncmd.SetConnectorEnabled{Store: store},
		SetOrgKey:    collectioncmd.SetOrgAPIKey{Store: store, Cipher: cipher, Env: os.Getenv},
		RemoveOrgKey: collectioncmd.RemoveOrgAPIKey{Store: store},
		SetMyKey:     collectioncmd.SetPersonalAPIKey{Store: store, Cipher: cipher},
		RemoveMyKey:  collectioncmd.RemovePersonalAPIKey{Store: store},
		KeyStorage:   cipher != nil,
	}, nil
}

// newMonitoring wires the monitoring context's HTTP port; author names come from identity's app layer.
func newMonitoring(pool *pgxpool.Pool, ch driver.Conn) (monitoringports.HTTP, error) {
	store := monitoringpg.New(pool)
	inserter, err := jobs.NewInserter(pool)
	if err != nil {
		return monitoringports.HTTP{}, err
	}
	users := userNames{query.UserNames{Store: identitypg.New(pool)}}
	get := monitoringquery.GetQuery{Store: store, Users: users}
	marked := falsePositivesByRun{intelquery.FalsePositivesByRun{
		Queries: intelQueries{get}, Store: intelch.NewQueryObservables(ch),
	}}
	return monitoringports.HTTP{
		List:          monitoringquery.ListQueries{Store: store, Users: users},
		Get:           get,
		Tree:          monitoringquery.QueryTree{Store: store},
		Preview:       monitoringquery.PreviewSchedule{Now: time.Now},
		CreateQueryUC: monitoringcmd.CreateQuery{Store: store},
		NewFolder:     monitoringcmd.CreateFolder{Store: store},
		Runs:          monitoringquery.ListRuns{Queries: store, Runs: store, FalsePositives: marked},
		Update:        monitoringcmd.UpdateQuery{Store: store, Now: time.Now},
		Delete:        monitoringcmd.DeleteQuery{Store: monitoringpg.NewQueryDeleter(pool, inserter)},
		Views: monitoringquery.ListUnifiedViews{
			Store: store,
			Users: users,
			Counts: viewObservableCounter{
				intelquery.ViewObservableCountsOf{Store: intelch.NewViewObservables(ch)},
			},
		},
		View:         monitoringquery.GetUnifiedView{Store: store, Users: users},
		NewView:      monitoringcmd.CreateUnifiedView{Store: store},
		ViewTree:     monitoringquery.ViewTree{Store: store},
		ViewEvents:   monitoringquery.ListViewEvents{Views: store, Events: store},
		EditView:     monitoringcmd.UpdateUnifiedView{Store: store},
		AddMembers:   monitoringcmd.AddViewMembers{Store: store},
		RemoveMember: monitoringcmd.RemoveViewMember{Store: store},
		DeleteView:   monitoringcmd.DeleteUnifiedView{Store: store},
		Events:       monitoringquery.ListEvents{Queries: store, Events: store},
		NewEvent:     monitoringcmd.CreateEvent{Store: store, Now: time.Now},
		ChangeEvent:  monitoringcmd.UpdateEvent{Store: store, Now: time.Now},
		RemoveEvent:  monitoringcmd.DeleteEvent{Store: store},
		Run: monitoringcmd.RunNow{
			Queries:    store,
			Runs:       monitoringpg.NewRunStore(pool, inserter),
			Connectors: connectorStates{collectionquery.ConnectorStates{Store: collectionpg.New(pool)}},
		},
	}, nil
}

// newAlerting wires the alerting context's HTTP port, with sending (ADR-0014): the SMTP server from config, Slack
// and Mattermost bot tokens from environment variables or stored encrypted with INTELCRON_SECRET_KEY.
func newAlerting(
	pool *pgxpool.Pool,
	ch driver.Conn,
	get monitoringquery.GetQuery,
	cfg config.Config,
) (alertingports.HTTP, error) {
	store := alertingpg.New(pool)
	inserter, err := jobs.NewInserter(pool)
	if err != nil {
		return alertingports.HTTP{}, err
	}
	assets := alertingpg.NewAssets(pool, inserter)
	queries := alertingQueries{
		q:    get,
		runs: monitoringquery.CountCompleteRuns{Store: monitoringpg.NewRunStore(pool, inserter)},
	}
	integrations, cipher, err := newIntegrations(store, cfg)
	if err != nil {
		return alertingports.HTTP{}, err
	}
	alerts := alertingpg.NewAlerts(pool, inserter)
	return alertingports.HTTP{
		Integrations:      alertingcmd.GetIntegrations{Integrations: integrations},
		SetIntegration:    alertingcmd.SetIntegration{Integrations: integrations, Cipher: cipher},
		RemoveIntegration: alertingcmd.RemoveIntegration{Integrations: integrations},
		Test: alertingcmd.TestChannel{
			Channels:     store,
			Integrations: integrations,
			Senders:      newSenders(cfg),
			PublicURL:    strings.TrimRight(cfg.PublicURL, "/"),
			AppName:      cfg.AppName,
		},
		Channels:      alertingquery.ListChannels{Store: store},
		NewChannel:    alertingcmd.CreateChannel{Store: store},
		ChangeChannel: alertingcmd.UpdateChannel{Store: store},
		RemoveChannel: alertingcmd.DeleteChannel{Store: store},
		Rules:         alertingquery.ListAlertRules{Queries: queries, Store: store},
		NewRule:       alertingcmd.CreateAlertRule{Queries: queries, Store: store},
		ChangeRule:    alertingcmd.UpdateAlertRule{Queries: queries, Store: store},
		RemoveRule:    alertingcmd.DeleteAlertRule{Queries: queries, Store: store},
		Alerts: alertingquery.ListAlerts{
			Queries: queries, Store: alerts, Users: userNames{query.UserNames{Store: identitypg.New(pool)}},
		},
		Acknowledge: alertingcmd.AcknowledgeAlerts{Queries: queries, Store: alerts},
		Assets: alertingquery.ListAssets{
			Store:       assets,
			Users:       userNames{query.UserNames{Store: identitypg.New(pool)}},
			Matches:     alertingch.NewAssetMatches(ch),
			Generations: assets,
			Tracked:     trackedTypes{monitoringquery.QueryTree{Store: monitoringpg.New(pool)}},
		},
		NewAsset:     alertingcmd.CreateAsset{Store: assets},
		ChangeAsset:  alertingcmd.UpdateAsset{Store: assets},
		RemoveAsset:  alertingcmd.DeleteAsset{Store: assets},
		AssetsBulk:   alertingcmd.BulkAssets{Store: assets},
		AssetsImport: alertingcmd.ImportAssets{Store: assets},
		AssetsExport: alertingquery.ExportAssets{Store: assets},
	}, nil
}

// newIntegrations resolves how Channel kinds send; the cipher is nil (not a nil pointer) without a secret key.
func newIntegrations(
	store alertingpg.Store,
	cfg config.Config,
) (alertingcmd.IntegrationResolver, alertingcmd.Cipher, error) {
	i := alertingcmd.IntegrationResolver{
		Store: store, Env: os.Getenv,
		Email: alertingdomain.EmailState{Configured: cfg.SMTP.Enabled(), From: cfg.SMTP.From},
	}
	if len(cfg.SecretKey) == 0 {
		return i, nil, nil
	}
	box, err := secrets.New(cfg.SecretKey)
	if err != nil {
		return i, nil, err
	}
	i.Box = box
	return i, box, nil
}

// newSenders are the senders per Channel kind; email only with a mail server.
func newSenders(cfg config.Config) map[alertingdomain.ChannelKind]alertingcmd.Sender {
	senders := map[alertingdomain.ChannelKind]alertingcmd.Sender{
		alertingdomain.Slack:      notify.NewSlack(cfg.SlackBaseURL),
		alertingdomain.Mattermost: notify.NewMattermost(),
	}
	if cfg.SMTP.Enabled() {
		senders[alertingdomain.Email] = notify.Email{Server: notify.SMTPServer(cfg.SMTP)}
	}
	return senders
}

// alertingQueries adapts monitoring's GetQuery and CountCompleteRuns to alerting's Queries interface (ADR-0007).
type alertingQueries struct {
	q    monitoringquery.GetQuery
	runs monitoringquery.CountCompleteRuns
}

// Query implements alerting's Queries: the Query's author, its Tracked Observable types and how many complete Runs
// it has. Returns alerting's ErrNotFound when the Query is not in the signed-in user's Organization.
func (a alertingQueries) Query(ctx context.Context, queryID string) (alertingdomain.QueryFacts, error) {
	q, err := a.q.Handle(ctx, queryID)
	if errors.Is(err, monitoringdomain.ErrNotFound) {
		return alertingdomain.QueryFacts{}, alertingdomain.ErrNotFound
	}
	if err != nil {
		return alertingdomain.QueryFacts{}, err
	}
	complete, err := a.runs.Handle(ctx, q.ID)
	if err != nil {
		return alertingdomain.QueryFacts{}, err
	}
	return alertingdomain.QueryFacts{
		ID:           q.ID,
		AuthorID:     q.AuthorID,
		TrackedTypes: q.TrackedTypes,
		CompleteRuns: complete,
	}, nil
}

// newIntel wires the intel context's HTTP port; it asks monitoring's app layer about Queries and Unified views. False
// positive marks: history in PostgreSQL (with the outbox job), current marks in ClickHouse (ADR-0012).
func newIntel(b backends, monitoring monitoringports.HTTP) (intelports.HTTP, error) {
	pool, ch, log := b.pool, b.ch, b.log
	get, tree, view := monitoring.Get, monitoring.Tree, monitoring.View
	inserter, err := jobs.NewInserter(pool)
	if err != nil {
		return intelports.HTTP{}, err
	}
	directory := queryDirectory{tree, monitoringquery.DeletedQueries{Store: monitoringpg.New(pool)}}
	marks := intelpg.New(pool, inserter)
	index := intelch.NewFalsePositives(ch)
	return intelports.HTTP{
		QueryObservables: intelquery.ListQueryObservables{
			Queries: intelQueries{get},
			Store:   intelch.NewQueryObservables(ch),
			Marks:   marks,
			Names:   userNames{query.UserNames{Store: identitypg.New(pool)}},
			Assets:  intelch.NewAssetMatches(ch),
			Now:     time.Now,
		},
		Mark:   intelcmd.MarkFalsePositives{Queries: intelQueries{get}, Store: marks, Index: index, Log: log},
		Unmark: intelcmd.UnmarkFalsePositives{Queries: intelQueries{get}, Store: marks, Index: index, Log: log},
		OrgObservables: intelquery.ListOrgObservables{
			Queries: directory,
			Store:   intelch.NewOrgObservables(ch),
			Assets:  intelch.NewAssetMatches(ch),
			Now:     time.Now,
		},
		Sightings: intelquery.GetObservableSightings{
			Queries: directory, Store: intelch.NewOrgObservables(ch), Marks: marks,
			Names:      userNames{query.UserNames{Store: identitypg.New(pool)}},
			Links:      newConnectors(b.cfg, b.log).links(),
			Connectors: connectorStates{collectionquery.ConnectorStates{Store: collectionpg.New(pool)}},
			Assets:     newObservableAssets(pool, ch),
		},
		ViewObservables: intelquery.ListViewObservables{
			Views:  intelViews{view},
			Store:  intelch.NewViewObservables(ch),
			Assets: intelch.NewAssetMatches(ch),
		},
		ExportQuery: intelquery.ExportQueryObservables{
			Queries: intelQueries{get}, Directory: directory, Store: intelch.NewExports(ch),
			Names: userNames{query.UserNames{Store: identitypg.New(pool)}}, Now: time.Now,
		},
		ExportView: intelquery.ExportViewObservables{
			Views: intelViews{view}, Directory: directory, Store: intelch.NewExports(ch),
			Names: userNames{query.UserNames{Store: identitypg.New(pool)}},
		},
		AssetMatches: intelquery.AssetMatches{
			Queries: intelQueries{get}, Directory: directory, Views: intelViews{view},
			Store:  intelch.NewAssetMatches(ch),
			Assets: assetDirectory{alertingquery.AssetLookup{Store: alertingpg.New(pool)}},
		},
		ExportOrg: intelquery.ExportOrgObservables{
			Queries: directory, Store: intelch.NewExports(ch),
			Names: userNames{query.UserNames{Store: identitypg.New(pool)}}, Now: time.Now,
		},
		ViewSummary: intelquery.GetViewSummary{
			Views: intelViews{view},
			Store: intelch.NewViewObservables(ch),
			Now:   time.Now,
		},
		ViewTrend: intelquery.GetViewTrend{Views: intelViews{view}, Store: intelch.NewViewObservables(ch)},
	}, nil
}

// queryDirectory adapts monitoring's QueryTree and DeletedQueries to intel's QueryDirectory (ADR-0007).
type queryDirectory struct {
	q       monitoringquery.QueryTree
	deleted monitoringquery.DeletedQueries
}

// DeletedQueries implements intel's QueryDirectory: the Organization's deleted Queries, which the Observables
// side panel still lists (faded).
func (d queryDirectory) DeletedQueries(ctx context.Context) ([]intelquery.QueryInfo, error) {
	refs, err := d.deleted.Handle(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]intelquery.QueryInfo, len(refs))
	for i, r := range refs {
		out[i] = intelquery.QueryInfo{ID: r.ID, Name: r.Name, Connector: r.Connector, Labels: r.Labels}
	}
	return out, nil
}

// Queries implements intel's QueryDirectory: the Organization's Queries that are not deleted, with their Connector
// and Labels (for the Observables overview's facets), author, Confidence and TLP marking (for exports).
func (d queryDirectory) Queries(ctx context.Context) ([]intelquery.QueryInfo, error) {
	_, refs, err := d.q.Handle(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]intelquery.QueryInfo, len(refs))
	for i, r := range refs {
		out[i] = intelquery.QueryInfo{
			ID: r.ID, Name: r.Name, Connector: r.Connector, Labels: r.Labels,
			AuthorID: r.AuthorID, Confidence: string(r.Confidence), TLP: string(r.TLP), TrackedTypes: r.TrackedTypes,
		}
	}
	return out, nil
}

// intelQueries adapts monitoring's GetQuery to intel's Queries interface (ADR-0007).
type intelQueries struct{ q monitoringquery.GetQuery }

// Query implements intel's Queries: the Query's author and Tracked Observable types. Returns intel's ErrNotFound when
// the Query is not in the signed-in user's Organization.
func (t intelQueries) Query(ctx context.Context, queryID string) (inteldomain.QueryFacts, error) {
	q, err := t.q.Handle(ctx, queryID)
	if errors.Is(err, monitoringdomain.ErrNotFound) {
		return inteldomain.QueryFacts{}, inteldomain.ErrNotFound
	}
	if err != nil {
		return inteldomain.QueryFacts{}, err
	}
	return inteldomain.QueryFacts{ID: q.ID, AuthorID: q.AuthorID, TrackedTypes: q.TrackedTypes}, nil
}

// falsePositivesByRun adapts intel's FalsePositivesByRun to monitoring's interface (ADR-0007).
type falsePositivesByRun struct {
	q intelquery.FalsePositivesByRun
}

// ByRun implements monitoring's FalsePositivesByRun: per Run and Observable type, how many of the Observables the
// Run saw first are now marked False positive (the Runs tab leaves them out of New Observables).
func (f falsePositivesByRun) ByRun(ctx context.Context, queryID string) (map[string]map[string]int, error) {
	return f.q.Handle(ctx, queryID)
}

// userNames adapts identity's UserNames use case to monitoring's interface.
type userNames struct{ q query.UserNames }

// UserNames implements the UserNames interfaces of monitoring, intel and alerting: display names by user id, for the
// users of the Organization only.
func (u userNames) UserNames(ctx context.Context, orgID string, ids []string) (map[string]string, error) {
	return u.q.Handle(ctx, orgID, ids)
}

// observableCounter lets collection count Observables through intel's app layer (ADR-0007: contexts talk via app
// interfaces), without collection importing intel.
type observableCounter struct{ q intelquery.ExtractObservables }

// CountObservables implements collection's ObservableCounter for Test search: how many unique Observables of each
// type a page of Results holds. Returns an error for a format without an extractor or a Result that cannot be read.
func (o observableCounter) CountObservables(schema string, results [][]byte) (map[string]int, error) {
	observables, err := o.q.Handle(schema, results)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, i := range observables {
		counts[string(i.Type)]++
	}
	return counts, nil
}

// backends are the databases, configuration and logger that the wiring functions share; serve opens and closes them.
type backends struct {
	pool *pgxpool.Pool
	ch   driver.Conn
	cfg  config.Config
	log  *slog.Logger
}

// mountAPI mounts /api/v1 on mux: every operation reads the session cookie, and all but the public ones
// require a signed-in user. Returns an error when a context's port cannot be built (e.g. an invalid
// INTELCRON_SECRET_KEY or an identity provider that cannot be reached).
func mountAPI(ctx context.Context, mux *http.ServeMux, b backends) error {
	pool, ch, cfg, log := b.pool, b.ch, b.cfg, b.log
	identity, err := newIdentity(ctx, pool, cfg, log)
	if err != nil {
		return err
	}
	collection, err := newCollection(pool, cfg, log)
	if err != nil {
		return err
	}
	monitoring, err := newMonitoring(pool, ch)
	if err != nil {
		return err
	}
	intel, err := newIntel(b, monitoring)
	if err != nil {
		return err
	}
	alerting, err := newAlerting(pool, ch, monitoring.Get, cfg)
	if err != nil {
		return err
	}
	ports := api{
		alertingHTTP:   alerting,
		collectionHTTP: collection,
		identityHTTP:   identity,
		intelHTTP:      intel,
		monitoringHTTP: monitoring,
	}
	httpapi.Mount(mux, ports, httpapi.Options{
		Middlewares:       []func(http.Handler) http.Handler{identity.SessionMiddleware},
		StrictMiddlewares: []gen.StrictMiddlewareFunc{identityports.RequireSession(publicOperations)},
	}, log)
	return nil
}

// viewObservableCounter adapts intel's ViewObservableCountsOf to monitoring's ViewObservableCounter (ADR-0007).
type viewObservableCounter struct {
	q intelquery.ViewObservableCountsOf
}

// ViewObservableCounts implements monitoring's ViewObservableCounter: per Unified view, its distinct Observables and
// the share found by more than one member, for the Unified views overview.
func (c viewObservableCounter) ViewObservableCounts(
	ctx context.Context,
	views []monitoringdomain.UnifiedView,
) (map[string]monitoringdomain.ViewObservableCounts, error) {
	facts := make([]inteldomain.ViewFacts, len(views))
	for i, v := range views {
		facts[i] = viewFactsOf(v)
	}
	counts, err := c.q.Handle(ctx, facts)
	if err != nil {
		return nil, err
	}
	out := make(map[string]monitoringdomain.ViewObservableCounts, len(counts))
	for id, n := range counts {
		out[id] = monitoringdomain.ViewObservableCounts{
			Distinct:   n.Distinct,
			OverlapPct: inteldomain.OverlapPct(n.Distinct, n.Shared),
		}
	}
	return out, nil
}

// intelViews adapts monitoring's GetUnifiedView to intel's Views interface (ADR-0007).
type intelViews struct {
	q monitoringquery.GetUnifiedView
}

// View implements intel's Views: a Unified view's members and when each joined. Returns intel's ErrNotFound when the
// view is not in the signed-in user's Organization.
func (v intelViews) View(ctx context.Context, viewID string) (inteldomain.ViewFacts, error) {
	view, err := v.q.Handle(ctx, viewID)
	if errors.Is(err, monitoringdomain.ErrNotFound) {
		return inteldomain.ViewFacts{}, inteldomain.ErrNotFound
	}
	if err != nil {
		return inteldomain.ViewFacts{}, err
	}
	return viewFactsOf(view), nil
}

// viewFactsOf is the part of a Unified view that intel needs: its id and its members with their Connector, Tracked
// Observable types and when they joined.
func viewFactsOf(v monitoringdomain.UnifiedView) inteldomain.ViewFacts {
	out := inteldomain.ViewFacts{ID: v.ID, Name: v.Name, Members: make([]inteldomain.ViewMember, len(v.Members))}
	for i, m := range v.Members {
		out.Members[i] = inteldomain.ViewMember{
			QueryID:      m.QueryID,
			Name:         m.Name,
			Connector:    m.Connector,
			TrackedTypes: m.TrackedTypes,
			AddedAt:      m.AddedAt,
		}
	}
	return out
}

// trackedTypes adapts monitoring's QueryTree to alerting's TrackedTypes (ADR-0007): only Observables of a Tracked
// Observable type count as matching an Asset (ADR-0021).
type trackedTypes struct{ q monitoringquery.QueryTree }

// TrackedTypes implements alerting's TrackedTypes.
func (t trackedTypes) TrackedTypes(ctx context.Context) (map[string][]string, error) {
	_, refs, err := t.q.Handle(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(refs))
	for _, r := range refs {
		out[r.ID] = r.TrackedTypes
	}
	return out, nil
}
