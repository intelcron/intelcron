// Package ports holds the alerting context's HTTP handlers and River workers (evaluate_run, send_alert).
package ports

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/app/query"
	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// HTTP implements the alerting operations of the generated StrictServerInterface.
type HTTP struct {
	Channels      query.ListChannels
	NewChannel    command.CreateChannel
	ChangeChannel command.UpdateChannel
	RemoveChannel command.DeleteChannel
	Rules         query.ListAlertRules
	NewRule       command.CreateAlertRule
	ChangeRule    command.UpdateAlertRule
	RemoveRule    command.DeleteAlertRule
	// Sending (ADR-0014): how each Channel kind sends, and a test message per Channel.
	Integrations      command.GetIntegrations
	SetIntegration    command.SetIntegration
	RemoveIntegration command.RemoveIntegration
	Test              command.TestChannel
	// Alerts a Query's rules fired, and acknowledging them.
	Alerts      query.ListAlerts
	Acknowledge command.AcknowledgeAlerts
	// Assets of the Organization (docs/PRODUCT.md: Asset).
	Assets       query.ListAssets
	NewAsset     command.CreateAsset
	ChangeAsset  command.UpdateAsset
	RemoveAsset  command.DeleteAsset
	AssetsBulk   command.BulkAssets
	AssetsImport command.ImportAssets
	AssetsExport query.ExportAssets
}

// ListChannels handles GET /api/v1/channels.
func (h HTTP) ListChannels(
	ctx context.Context,
	_ gen.ListChannelsRequestObject,
) (gen.ListChannelsResponseObject, error) {
	channels, err := h.Channels.Handle(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.ListChannels200JSONResponse{Items: make([]gen.Channel, len(channels))}
	for i, c := range channels {
		out.Items[i] = toChannel(c)
		rules := c.Rules
		out.Items[i].Rules = &rules
		if d := c.LastDelivery; d != nil {
			last := &struct {
				At     time.Time                     `json:"at"`
				Error  *string                       `json:"error,omitempty"`
				Status gen.ChannelLastDeliveryStatus `json:"status"`
			}{At: d.At.UTC(), Status: gen.ChannelLastDeliveryStatus(d.Status)}
			if d.Error != "" {
				reason := d.Error
				last.Error = &reason
			}
			out.Items[i].LastDelivery = last
		}
	}
	return out, nil
}

// CreateChannel handles POST /api/v1/channels.
func (h HTTP) CreateChannel(
	ctx context.Context,
	req gen.CreateChannelRequestObject,
) (gen.CreateChannelResponseObject, error) {
	if req.Body == nil {
		return gen.CreateChannel400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Channel."),
			),
		}, nil
	}
	c, err := h.NewChannel.Handle(
		ctx,
		domain.Channel{Name: req.Body.Name, Kind: domain.ChannelKind(req.Body.Kind), Target: req.Body.Target},
	)
	if pr, ok := invalid(err); ok {
		return gen.CreateChannel400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.CreateChannel403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only Admins manage Channels."),
		), nil
	case errors.Is(err, domain.ErrChannelNameTaken):
		return gen.CreateChannel409ApplicationProblemPlusJSONResponse(
			conflict("/name", "A Channel with this name already exists."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.CreateChannel201JSONResponse(toChannel(c)), nil
}

// UpdateChannel handles PATCH /api/v1/channels/{channelId}.
func (h HTTP) UpdateChannel(
	ctx context.Context,
	req gen.UpdateChannelRequestObject,
) (gen.UpdateChannelResponseObject, error) {
	if req.Body == nil {
		return gen.UpdateChannel400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the changes."),
			),
		}, nil
	}
	change := domain.ChannelChange{Name: req.Body.Name, Target: req.Body.Target}
	if req.Body.Kind != nil {
		k := domain.ChannelKind(*req.Body.Kind)
		change.Kind = &k
	}
	c, err := h.ChangeChannel.Handle(ctx, req.ChannelID.String(), change)
	if pr, ok := invalid(err); ok {
		return gen.UpdateChannel400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.UpdateChannel403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only Admins manage Channels."),
		), nil
	case errors.Is(err, domain.ErrNotFound):
		return gen.UpdateChannel404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Channel."),
		), nil
	case errors.Is(err, domain.ErrChannelNameTaken):
		return gen.UpdateChannel409ApplicationProblemPlusJSONResponse(
			conflict("/name", "A Channel with this name already exists."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.UpdateChannel200JSONResponse(toChannel(c)), nil
}

// DeleteChannel handles DELETE /api/v1/channels/{channelId}.
func (h HTTP) DeleteChannel(
	ctx context.Context,
	req gen.DeleteChannelRequestObject,
) (gen.DeleteChannelResponseObject, error) {
	err := h.RemoveChannel.Handle(ctx, req.ChannelID.String())
	var inUse domain.ChannelInUseError
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.DeleteChannel403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, "Only Admins manage Channels."),
			),
		}, nil
	case errors.Is(err, domain.ErrNotFound):
		return gen.DeleteChannel404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Channel."),
		), nil
	case errors.As(err, &inUse):
		return gen.DeleteChannel409ApplicationProblemPlusJSONResponse(problem(http.StatusConflict, inUse.Error())), nil
	case err != nil:
		return nil, err
	}
	return gen.DeleteChannel204Response{}, nil
}

// ListAlertRules handles GET /api/v1/queries/{queryId}/alert-rules.
func (h HTTP) ListAlertRules(
	ctx context.Context,
	req gen.ListAlertRulesRequestObject,
) (gen.ListAlertRulesResponseObject, error) {
	rules, err := h.Rules.Handle(ctx, req.QueryID.String())
	if errors.Is(err, domain.ErrNotFound) {
		return gen.ListAlertRules404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "No such Query."),
			),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.ListAlertRules200JSONResponse{Items: make([]gen.AlertRule, len(rules))}
	for i, r := range rules {
		out.Items[i] = toRule(r)
	}
	return out, nil
}

// CreateAlertRule handles POST /api/v1/queries/{queryId}/alert-rules.
func (h HTTP) CreateAlertRule(
	ctx context.Context,
	req gen.CreateAlertRuleRequestObject,
) (gen.CreateAlertRuleResponseObject, error) {
	if req.Body == nil {
		return gen.CreateAlertRule400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Alert rule."),
			),
		}, nil
	}
	b := req.Body
	r := domain.AlertRule{
		Type:      domain.RuleType(b.Type),
		Enabled:   b.Enabled == nil || *b.Enabled,
		ChannelID: b.ChannelID.String(),
		Volume:    volumeOf(b.Volume),
	}
	if b.NewHitTypes != nil {
		r.NewHitTypes = observableTypes(*b.NewHitTypes)
	}
	if b.Sensitivity != nil {
		r.Sensitivity = string(*b.Sensitivity)
	}
	created, err := h.NewRule.Handle(ctx, req.QueryID.String(), r)
	if pr, ok := invalid(err); ok {
		return gen.CreateAlertRule400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.CreateAlertRule404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Query."),
		), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.CreateAlertRule403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only the Query's author or an Admin can change its Alert rules."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.CreateAlertRule201JSONResponse(toRule(created)), nil
}

// UpdateAlertRule handles PATCH /api/v1/queries/{queryId}/alert-rules/{ruleId}.
func (h HTTP) UpdateAlertRule(
	ctx context.Context,
	req gen.UpdateAlertRuleRequestObject,
) (gen.UpdateAlertRuleResponseObject, error) {
	if req.Params.IfMatch == nil || strings.TrimSpace(*req.Params.IfMatch) == "" {
		return gen.UpdateAlertRule428ApplicationProblemPlusJSONResponse(
			problem(http.StatusPreconditionRequired, "Send If-Match with the rule's version."),
		), nil
	}
	if req.Body == nil {
		return gen.UpdateAlertRule400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the changes."),
			),
		}, nil
	}
	b := req.Body
	c := domain.AlertRuleChange{Enabled: b.Enabled, Volume: volumeOf(b.Volume)}
	if b.Type != nil {
		t := domain.RuleType(*b.Type)
		c.Type = &t
	}
	if b.ChannelID != nil {
		id := b.ChannelID.String()
		c.ChannelID = &id
	}
	if b.NewHitTypes != nil {
		types := observableTypes(*b.NewHitTypes)
		c.NewHitTypes = &types
	}
	if b.Sensitivity != nil {
		s := string(*b.Sensitivity)
		c.Sensitivity = &s
	}
	version := strings.Trim(strings.TrimPrefix(strings.TrimSpace(*req.Params.IfMatch), "W/"), `"`)
	changed, err := h.ChangeRule.Handle(ctx, req.QueryID.String(), req.RuleID.String(), version, c)
	if pr, ok := invalid(err); ok {
		return gen.UpdateAlertRule400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.UpdateAlertRule404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Alert rule."),
		), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.UpdateAlertRule403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only the Query's author or an Admin can change its Alert rules."),
		), nil
	case errors.Is(err, domain.ErrVersionMismatch):
		return gen.UpdateAlertRule412ApplicationProblemPlusJSONResponse(
			problem(
				http.StatusPreconditionFailed,
				"This Alert rule was changed meanwhile. Reload to see the latest version.",
			),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.UpdateAlertRule200JSONResponse(toRule(changed)), nil
}

// DeleteAlertRule handles DELETE /api/v1/queries/{queryId}/alert-rules/{ruleId}.
func (h HTTP) DeleteAlertRule(
	ctx context.Context,
	req gen.DeleteAlertRuleRequestObject,
) (gen.DeleteAlertRuleResponseObject, error) {
	err := h.RemoveRule.Handle(ctx, req.QueryID.String(), req.RuleID.String())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.DeleteAlertRule404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Alert rule."),
		), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.DeleteAlertRule403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, "Only the Query's author or an Admin can change its Alert rules."),
			),
		}, nil
	case err != nil:
		return nil, err
	}
	return gen.DeleteAlertRule204Response{}, nil
}

func toRule(r domain.AlertRule) gen.AlertRule {
	id, _ := uuid.Parse(r.ID)
	out := gen.AlertRule{
		ID: id, Type: gen.AlertRuleType(r.Type), Enabled: r.Enabled, Channel: toChannel(r.Channel),
		NewHitTypes: make([]gen.ObservableType, len(r.NewHitTypes)), Version: r.Version(),
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
	for i, t := range r.NewHitTypes {
		out.NewHitTypes[i] = gen.ObservableType(t)
	}
	if v := r.Volume; v != nil {
		out.Volume = &gen.VolumeCondition{
			Direction: gen.VolumeConditionDirection(v.Direction),
			Unit:      gen.VolumeConditionUnit(v.Unit),
			Threshold: v.Threshold,
		}
	}
	if r.Sensitivity != "" {
		s := gen.AnomalySensitivity(r.Sensitivity)
		out.Sensitivity = &s
	}
	if l := r.Learning; l != nil {
		out.Learning = &struct {
			Needed int `json:"needed"`
			Runs   int `json:"runs"`
		}{Needed: l.Needed, Runs: l.Runs}
	}
	return out
}

func volumeOf(v *gen.VolumeCondition) *domain.Volume {
	if v == nil {
		return nil
	}
	return &domain.Volume{Direction: string(v.Direction), Unit: string(v.Unit), Threshold: v.Threshold}
}

func observableTypes(types []gen.ObservableType) []string {
	out := make([]string, len(types))
	for i, t := range types {
		out[i] = string(t)
	}
	return out
}

func toChannel(c domain.Channel) gen.Channel {
	id, _ := uuid.Parse(c.ID)
	return gen.Channel{
		ID:        id,
		Name:      c.Name,
		Kind:      gen.ChannelKind(c.Kind),
		Target:    c.Target,
		CreatedAt: c.CreatedAt.UTC(),
		UpdatedAt: c.UpdatedAt.UTC(),
	}
}

func problem(status int, detail string) gen.Problem {
	return gen.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: &detail}
}

// conflict is a 409 problem that points at the field in conflict.
func conflict(pointer, detail string) gen.Problem {
	p := problem(http.StatusConflict, detail)
	p.Errors = &[]struct {
		Detail  string `json:"detail"`
		Pointer string `json:"pointer"`
	}{{Pointer: pointer, Detail: detail}}
	return p
}

// invalid turns a domain.InvalidFieldError into a 400 problem with a pointer (ADR-0009).
func invalid(err error) (gen.ProblemApplicationProblemPlusJSONResponse, bool) {
	var e domain.InvalidFieldError
	if !errors.As(err, &e) {
		return gen.ProblemApplicationProblemPlusJSONResponse{}, false
	}
	p := problem(http.StatusBadRequest, e.Reason)
	p.Errors = &[]struct {
		Detail  string `json:"detail"`
		Pointer string `json:"pointer"`
	}{{Pointer: e.Field, Detail: e.Reason}}
	return gen.ProblemApplicationProblemPlusJSONResponse(p), true
}
