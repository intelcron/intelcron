package ports

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// GetChannelIntegrations handles GET /api/v1/channel-integrations.
func (h HTTP) GetChannelIntegrations(
	ctx context.Context,
	_ gen.GetChannelIntegrationsRequestObject,
) (gen.GetChannelIntegrationsResponseObject, error) {
	state, err := h.Integrations.Handle(ctx)
	if errors.Is(err, auth.ErrForbidden) {
		return gen.GetChannelIntegrations403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, adminsOnly),
			),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.GetChannelIntegrations200JSONResponse(toIntegrations(state)), nil
}

// SetChannelIntegration handles PUT /api/v1/channel-integrations/{kind}.
func (h HTTP) SetChannelIntegration(
	ctx context.Context,
	req gen.SetChannelIntegrationRequestObject,
) (gen.SetChannelIntegrationResponseObject, error) {
	if req.Body == nil {
		return gen.SetChannelIntegration400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the token."),
			),
		}, nil
	}
	server := ""
	if req.Body.ServerURL != nil {
		server = *req.Body.ServerURL
	}
	state, err := h.SetIntegration.Handle(ctx, domain.IntegrationKind(req.Kind), req.Body.Token, server)
	if pr, ok := invalid(err); ok {
		return gen.SetChannelIntegration400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.SetChannelIntegration403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, adminsOnly),
		), nil
	case errors.Is(err, domain.ErrTokenFromEnv), errors.Is(err, domain.ErrTokenStorageOff):
		return gen.SetChannelIntegration409ApplicationProblemPlusJSONResponse(
			problem(http.StatusConflict, capitalize(err.Error())+"."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.SetChannelIntegration200JSONResponse(toIntegrations(state)), nil
}

// RemoveChannelIntegration handles DELETE /api/v1/channel-integrations/{kind}.
func (h HTTP) RemoveChannelIntegration(
	ctx context.Context,
	req gen.RemoveChannelIntegrationRequestObject,
) (gen.RemoveChannelIntegrationResponseObject, error) {
	state, err := h.RemoveIntegration.Handle(ctx, domain.IntegrationKind(req.Kind))
	if errors.Is(err, auth.ErrForbidden) {
		return gen.RemoveChannelIntegration403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, adminsOnly),
			),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.RemoveChannelIntegration200JSONResponse(toIntegrations(state)), nil
}

// TestChannel handles POST /api/v1/channels/{channelId}/test.
func (h HTTP) TestChannel(
	ctx context.Context,
	req gen.TestChannelRequestObject,
) (gen.TestChannelResponseObject, error) {
	err := h.Test.Handle(ctx, req.ChannelID.String())
	var notSetUp domain.NotSetUpError
	var delivery domain.DeliveryError
	switch {
	case err == nil:
		return gen.TestChannel200JSONResponse{SentAt: time.Now().UTC()}, nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.TestChannel403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, adminsOnly),
			),
		}, nil
	case errors.Is(err, domain.ErrNotFound):
		return gen.TestChannel404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Channel."),
		), nil
	case errors.As(err, &notSetUp), errors.Is(err, domain.ErrCannotDecrypt):
		return gen.TestChannel409ApplicationProblemPlusJSONResponse(problem(http.StatusConflict, err.Error())), nil
	case errors.As(err, &delivery):
		return gen.TestChannel502ApplicationProblemPlusJSONResponse(
			problem(http.StatusBadGateway, delivery.Reason),
		), nil
	}
	return nil, err
}

const adminsOnly = "Only Admins manage Channels."

func toIntegrations(s domain.Integrations) gen.ChannelIntegrations {
	out := gen.ChannelIntegrations{
		Slack:        toToken(s.Slack),
		Mattermost:   toToken(s.Mattermost),
		TokenStorage: s.TokenStorage,
	}
	out.Email.Configured = s.Email.Configured
	if s.Email.Configured {
		from := s.Email.From
		out.Email.From = &from
	}
	return out
}

func toToken(i domain.Integration) gen.TokenIntegration {
	out := gen.TokenIntegration{Source: gen.TokenIntegrationSource(i.Source), EnvVar: domain.TokenEnvVar(i.Kind)}
	if i.Last4 != "" {
		last4 := i.Last4
		out.Last4 = &last4
	}
	if i.ServerURL != "" {
		u := i.ServerURL
		out.ServerURL = &u
	}
	return out
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
