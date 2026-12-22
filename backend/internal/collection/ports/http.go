// Package ports holds the collection context's incoming adapters: its part of the generated OpenAPI
// interface (ADR-0007, ADR-0009).
package ports

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// HTTP implements the collection operations of gen.StrictServerInterface.
type HTTP struct {
	ListConnectorsQuery query.ListConnectors
	SetEnabled          command.SetConnectorEnabled
	SetOrgKey           command.SetOrgAPIKey
	RemoveOrgKey        command.RemoveOrgAPIKey
	SetMyKey            command.SetPersonalAPIKey
	RemoveMyKey         command.RemovePersonalAPIKey
	CheckKey            query.CheckAPIKey
	TestSearch          command.TestSearch
	// KeyStorage is true when INTELCRON_SECRET_KEY is set, so keys can be entered in the UI.
	KeyStorage bool
}

// ListConnectors handles GET /api/v1/connectors.
func (h HTTP) ListConnectors(
	ctx context.Context,
	_ gen.ListConnectorsRequestObject,
) (gen.ListConnectorsResponseObject, error) {
	connectors, err := h.ListConnectorsQuery.Handle(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]gen.Connector, 0, len(connectors))
	for _, c := range connectors {
		items = append(items, toAPI(c))
	}
	return gen.ListConnectors200JSONResponse{Items: items, KeyStorage: h.KeyStorage}, nil
}

// UpdateConnector handles PATCH /api/v1/connectors/{connectorId}.
func (h HTTP) UpdateConnector(
	ctx context.Context,
	req gen.UpdateConnectorRequestObject,
) (gen.UpdateConnectorResponseObject, error) {
	id := domain.ConnectorID(req.ConnectorID)
	if req.Body != nil {
		if err := h.SetEnabled.Handle(ctx, id, req.Body.Enabled); err != nil {
			if errors.Is(err, domain.ErrUnknownConnector) {
				return gen.UpdateConnector404ApplicationProblemPlusJSONResponse{
					ProblemApplicationProblemPlusJSONResponse: notFound(),
				}, nil
			}
			return nil, err
		}
	}
	c, err := h.one(ctx, id)
	if err != nil {
		return nil, err
	}
	return gen.UpdateConnector200JSONResponse(c), nil
}

// SetOrganizationAPIKey handles PUT /api/v1/connectors/{connectorId}/api-key.
func (h HTTP) SetOrganizationAPIKey(
	ctx context.Context,
	req gen.SetOrganizationAPIKeyRequestObject,
) (gen.SetOrganizationAPIKeyResponseObject, error) {
	id := domain.ConnectorID(req.ConnectorID)
	err := h.SetOrgKey.Handle(ctx, id, apiKeyOf(req.Body))
	var invalid domain.InvalidAPIKeyError
	switch {
	case errors.As(err, &invalid):
		return gen.SetOrganizationAPIKey400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: invalidKey(invalid),
		}, nil
	case errors.Is(err, domain.ErrUnknownConnector):
		return gen.SetOrganizationAPIKey404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Connector."),
		), nil
	case errors.Is(err, domain.ErrKeyFromEnv), errors.Is(err, domain.ErrKeyStorageOff):
		return gen.SetOrganizationAPIKey409ApplicationProblemPlusJSONResponse(
			problem(http.StatusConflict, err.Error()),
		), nil
	case err != nil:
		return nil, err
	}
	c, err := h.one(ctx, id)
	if err != nil {
		return nil, err
	}
	return gen.SetOrganizationAPIKey200JSONResponse(c), nil
}

// RemoveOrganizationAPIKey handles DELETE /api/v1/connectors/{connectorId}/api-key.
func (h HTTP) RemoveOrganizationAPIKey(
	ctx context.Context,
	req gen.RemoveOrganizationAPIKeyRequestObject,
) (gen.RemoveOrganizationAPIKeyResponseObject, error) {
	id := domain.ConnectorID(req.ConnectorID)
	if err := h.RemoveOrgKey.Handle(ctx, id); err != nil {
		if errors.Is(err, domain.ErrUnknownConnector) {
			return gen.RemoveOrganizationAPIKey404ApplicationProblemPlusJSONResponse{
				ProblemApplicationProblemPlusJSONResponse: notFound(),
			}, nil
		}
		return nil, err
	}
	c, err := h.one(ctx, id)
	if err != nil {
		return nil, err
	}
	return gen.RemoveOrganizationAPIKey200JSONResponse(c), nil
}

// SetPersonalAPIKey handles PUT /api/v1/connectors/{connectorId}/my-api-key.
func (h HTTP) SetPersonalAPIKey(
	ctx context.Context,
	req gen.SetPersonalAPIKeyRequestObject,
) (gen.SetPersonalAPIKeyResponseObject, error) {
	id := domain.ConnectorID(req.ConnectorID)
	err := h.SetMyKey.Handle(ctx, id, apiKeyOf(req.Body))
	var invalid domain.InvalidAPIKeyError
	switch {
	case errors.As(err, &invalid):
		return gen.SetPersonalAPIKey400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: invalidKey(invalid),
		}, nil
	case errors.Is(err, domain.ErrUnknownConnector):
		return gen.SetPersonalAPIKey404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Connector."),
		), nil
	case errors.Is(err, domain.ErrKeyStorageOff):
		return gen.SetPersonalAPIKey409ApplicationProblemPlusJSONResponse(
			problem(http.StatusConflict, err.Error()),
		), nil
	case err != nil:
		return nil, err
	}
	c, err := h.one(ctx, id)
	if err != nil {
		return nil, err
	}
	return gen.SetPersonalAPIKey200JSONResponse(c), nil
}

// RemovePersonalAPIKey handles DELETE /api/v1/connectors/{connectorId}/my-api-key.
func (h HTTP) RemovePersonalAPIKey(
	ctx context.Context,
	req gen.RemovePersonalAPIKeyRequestObject,
) (gen.RemovePersonalAPIKeyResponseObject, error) {
	id := domain.ConnectorID(req.ConnectorID)
	if err := h.RemoveMyKey.Handle(ctx, id); err != nil {
		if errors.Is(err, domain.ErrUnknownConnector) {
			return gen.RemovePersonalAPIKey404ApplicationProblemPlusJSONResponse{
				ProblemApplicationProblemPlusJSONResponse: notFound(),
			}, nil
		}
		return nil, err
	}
	c, err := h.one(ctx, id)
	if err != nil {
		return nil, err
	}
	return gen.RemovePersonalAPIKey200JSONResponse(c), nil
}

// one returns a single Connector's state after a change.
func (h HTTP) one(ctx context.Context, id domain.ConnectorID) (gen.Connector, error) {
	all, err := h.ListConnectorsQuery.Handle(ctx)
	if err != nil {
		return gen.Connector{}, err
	}
	for _, c := range all {
		if c.ID == id {
			return toAPI(c), nil
		}
	}
	return gen.Connector{}, domain.ErrUnknownConnector
}

func apiKeyOf(body *gen.APIKeyRequest) string {
	if body == nil || body.APIKey == nil {
		return ""
	}
	return *body.APIKey
}

func toAPI(c query.ConnectorState) gen.Connector {
	out := gen.Connector{
		ID:          gen.ConnectorID(c.ID),
		Name:        c.Name,
		Description: c.Description,
		Website:     c.Website,
		QuotaUnit: gen.QuotaUnit{
			Singular: c.QuotaUnit.Singular,
			Plural:   c.QuotaUnit.Plural,
			Period:   gen.QuotaUnitPeriod(c.QuotaUnit.Period),
		},
		Enabled: c.Enabled,
	}
	out.Queries.Total, out.Queries.Active = c.Queries.Total, c.Queries.Active
	if !c.LastUsed.IsZero() {
		at := c.LastUsed.UTC()
		out.LastUsedAt = &at
	}
	if c.StatusURL != "" {
		status := c.StatusURL
		out.StatusURL = &status
	}
	out.OrganizationKey.Source = gen.ConnectorOrganizationKeySource(c.OrgKey)
	out.OrganizationKey.EnvVars = c.EnvVars
	if c.OrgKeyLast4 != "" {
		last4 := c.OrgKeyLast4
		out.OrganizationKey.Last4 = &last4
	}
	out.PersonalKey.Set = c.MyKeySet
	if c.MyKeySet && c.MyKeyLast4 != "" {
		last4 := c.MyKeyLast4
		out.PersonalKey.Last4 = &last4
	}
	return out
}

func problem(status int, detail string) gen.Problem {
	return gen.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: &detail}
}

func notFound() gen.ProblemApplicationProblemPlusJSONResponse {
	return gen.ProblemApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Connector."))
}

func invalidKey(e domain.InvalidAPIKeyError) gen.ProblemApplicationProblemPlusJSONResponse {
	p := problem(http.StatusBadRequest, e.Reason)
	p.Errors = &[]struct {
		Detail  string `json:"detail"`
		Pointer string `json:"pointer"`
	}{{Pointer: "/apiKey", Detail: e.Reason}}
	return gen.ProblemApplicationProblemPlusJSONResponse(p)
}

// CheckAPIKey handles POST /api/v1/connectors/{connectorId}/key-check.
func (h HTTP) CheckAPIKey(
	ctx context.Context,
	req gen.CheckAPIKeyRequestObject,
) (gen.CheckAPIKeyResponseObject, error) {
	res, err := h.CheckKey.Handle(ctx, domain.ConnectorID(req.ConnectorID))
	switch {
	case errors.Is(err, domain.ErrUnknownConnector):
		return gen.CheckAPIKey404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: notFound(),
		}, nil
	case errors.Is(err, domain.ErrCheckNotSupported), errors.Is(err, domain.ErrConnectorOff),
		errors.Is(err, domain.ErrNoAPIKey), errors.Is(err, domain.ErrKeyStorageOff):
		return gen.CheckAPIKey409ApplicationProblemPlusJSONResponse(problem(http.StatusConflict, err.Error())), nil
	case errors.Is(err, domain.ErrPlatformUnreachable):
		return gen.CheckAPIKey502ApplicationProblemPlusJSONResponse(problem(http.StatusBadGateway, err.Error())), nil
	case err != nil:
		return nil, err
	}
	out := gen.CheckAPIKey200JSONResponse{Valid: res.Valid, KeyUsed: gen.KeyCheckKeyUsed(res.Use)}
	if res.Plan != "" {
		plan := res.Plan
		out.Plan = &plan
	}
	if res.Quota != nil {
		out.Quota = &struct {
			Limit int `json:"limit"`
			Used  int `json:"used"`
		}{Limit: res.Quota.Limit, Used: res.Quota.Used}
	}
	if res.Unlimited {
		unlimited := true
		out.Unlimited = &unlimited
	}
	if res.Balance != nil {
		out.Balance = &struct {
			Left     int64      `json:"left"`
			ResetsAt *time.Time `json:"resetsAt,omitempty"`
		}{Left: res.Balance.Left, ResetsAt: res.Balance.ResetsAt}
	}
	if res.Detail != "" {
		detail := res.Detail
		out.Detail = &detail
	}
	return out, nil
}

// RunTestSearch handles POST /api/v1/connectors/{connectorId}/test-search.
func (h HTTP) RunTestSearch(
	ctx context.Context,
	req gen.RunTestSearchRequestObject,
) (gen.RunTestSearchResponseObject, error) {
	var q string
	if req.Body != nil {
		q = req.Body.Query
	}
	res, err := h.TestSearch.Handle(ctx, domain.ConnectorID(req.ConnectorID), q, req.Params.IdempotencyKey)
	var (
		invalid  domain.InvalidQueryError
		rejected domain.QueryRejectedError
		busy     domain.RateLimitBusyError
	)
	bad := func(pointer, detail string) gen.RunTestSearchResponseObject {
		p := problem(http.StatusBadRequest, detail)
		p.Errors = &[]struct {
			Detail  string `json:"detail"`
			Pointer string `json:"pointer"`
		}{{Pointer: pointer, Detail: detail}}
		return gen.RunTestSearch400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(p),
		}
	}
	switch {
	case errors.As(err, &invalid):
		return bad("/query", invalid.Reason), nil
	case errors.As(err, &rejected):
		return bad("/query", rejected.Message), nil
	case errors.Is(err, domain.ErrIdempotencyKey):
		return gen.RunTestSearch400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, err.Error()),
			),
		}, nil
	case errors.Is(err, domain.ErrUnknownConnector):
		return gen.RunTestSearch404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Connector."),
		), nil
	case errors.Is(err, domain.ErrSearchNotSupported),
		errors.Is(err, domain.ErrConnectorOff),
		errors.Is(err, domain.ErrNoAPIKey),
		errors.Is(err, domain.ErrKeyStorageOff),
		errors.Is(err, domain.ErrDuplicateRequest),
		errors.Is(err, domain.ErrKeyRejected),
		errors.Is(err, domain.ErrQuotaExhausted):
		return gen.RunTestSearch409ApplicationProblemPlusJSONResponse(problem(http.StatusConflict, err.Error())), nil
	case errors.As(err, &busy):
		secs := int(math.Ceil(busy.RetryAfter.Seconds()))
		return gen.RunTestSearch429ApplicationProblemPlusJSONResponse{
			Body:    problem(http.StatusTooManyRequests, busy.Error()),
			Headers: gen.RunTestSearch429ResponseHeaders{RetryAfter: &secs},
		}, nil
	case errors.Is(err, domain.ErrPlatformTimeout):
		return gen.RunTestSearch504ApplicationProblemPlusJSONResponse(
			problem(http.StatusGatewayTimeout, err.Error()),
		), nil
	case errors.Is(err, domain.ErrPlatformUnreachable):
		return gen.RunTestSearch502ApplicationProblemPlusJSONResponse(problem(http.StatusBadGateway, err.Error())), nil
	case err != nil:
		return nil, err
	}
	out := gen.RunTestSearch200JSONResponse{
		TotalResults: res.Total,
		DurationMs:   int(res.Duration.Milliseconds()),
		KeyUsed:      gen.TestSearchResultKeyUsed(res.KeyUse),
	}
	out.Quota.Estimate, out.Quota.Used = res.QuotaEstimate, res.QuotaUsed
	for _, t := range []gen.ObservableType{
		gen.ObservableTypeIP,
		gen.ObservableTypeDomain,
		gen.ObservableTypeURL,
		gen.ObservableTypeHash,
		gen.ObservableTypeAsn,
		gen.ObservableTypePort,
	} {
		out.ObservableCounts = append(out.ObservableCounts, struct {
			Count int                `json:"count"`
			Type  gen.ObservableType `json:"type"`
		}{Count: res.ObservableCounts[string(t)], Type: t})
	}
	out.Sample = make([]struct {
		Context   string `json:"context"`
		Indicator string `json:"indicator"`
	}, len(res.Samples))
	for i, s := range res.Samples {
		out.Sample[i].Indicator, out.Sample[i].Context = s.Indicator, s.Context
	}
	return out, nil
}
