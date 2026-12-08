package ports

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// ListQueryAlerts handles GET /api/v1/queries/{queryId}/alerts.
func (h HTTP) ListQueryAlerts(
	ctx context.Context,
	req gen.ListQueryAlertsRequestObject,
) (gen.ListQueryAlertsResponseObject, error) {
	f := domain.AlertFilter{}
	if p := req.Params; p.Status != nil {
		f.Status = domain.AlertStatus(*p.Status)
	}
	// In the filter 0 means "the default"; a page or page size of 0 sent by the client is out of range, so it
	// becomes -1, which the use case refuses.
	f.Page, f.PageSize = sentOrUnset(req.Params.Page), sentOrUnset(req.Params.PageSize)
	page, err := h.Alerts.Handle(ctx, req.QueryID.String(), f)
	if pr, ok := invalid(err); ok {
		return gen.ListQueryAlerts400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if errors.Is(err, domain.ErrNotFound) {
		return gen.ListQueryAlerts404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Query."),
		), nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.ListQueryAlerts200JSONResponse{
		Items:    make([]gen.Alert, len(page.Items)),
		Page:     page.Page,
		PageSize: page.PageSize,
		Total:    page.Total,
		Open:     page.Open,
	}
	for i, a := range page.Items {
		out.Items[i] = toAlert(a, page.Names)
	}
	return out, nil
}

// sentOrUnset is a paging parameter for the filter: 0 when absent, -1 for a 0 the client sent.
func sentOrUnset(p *int) int {
	switch {
	case p == nil:
		return 0
	case *p == 0:
		return -1
	}
	return *p
}

// AcknowledgeQueryAlerts handles POST /api/v1/queries/{queryId}/alerts/acknowledge.
func (h HTTP) AcknowledgeQueryAlerts(
	ctx context.Context,
	req gen.AcknowledgeQueryAlertsRequestObject,
) (gen.AcknowledgeQueryAlertsResponseObject, error) {
	if req.Body == nil {
		return gen.AcknowledgeQueryAlerts400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Alerts to acknowledge."),
			),
		}, nil
	}
	ids := []string{}
	if req.Body.AlertIds != nil {
		for _, id := range *req.Body.AlertIds {
			ids = append(ids, id.String())
		}
	}
	all := req.Body.All != nil && *req.Body.All
	n, err := h.Acknowledge.Handle(ctx, req.QueryID.String(), ids, all)
	if pr, ok := invalid(err); ok {
		return gen.AcknowledgeQueryAlerts400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.AcknowledgeQueryAlerts403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only the Query's author or an Admin can acknowledge its Alerts."),
		), nil
	case errors.Is(err, domain.ErrNotFound):
		return gen.AcknowledgeQueryAlerts404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Query."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.AcknowledgeQueryAlerts200JSONResponse{Acknowledged: n}, nil
}

func toAlert(a domain.Alert, names map[string]string) gen.Alert {
	out := gen.Alert{
		Type:    gen.AlertRuleType(a.Type),
		FiredAt: a.FiredAt.UTC(),
		Summary: a.Summary(),
		Status:  gen.AlertStatus(a.Status),
	}
	out.ID, _ = uuid.Parse(a.ID)
	out.RunID, _ = uuid.Parse(a.RunID)
	if a.RuleID != "" {
		rule, _ := uuid.Parse(a.RuleID)
		out.RuleID = &rule
	}
	if o := a.Observable; o != nil {
		out.Observable = &gen.ObservableRef{Type: gen.ObservableType(o.Type), Value: o.Value}
	}
	if a.AcknowledgedAt != nil {
		at := a.AcknowledgedAt.UTC()
		out.AcknowledgedAt = &at
	}
	if a.AcknowledgedBy != "" {
		by, _ := uuid.Parse(a.AcknowledgedBy)
		out.AcknowledgedBy = &struct {
			DisplayName string    `json:"displayName"`
			ID          uuid.UUID `json:"id"`
		}{DisplayName: names[a.AcknowledgedBy], ID: by}
	}
	if d := a.Delivery; d != nil {
		out.Delivery = &struct {
			Error  *string                 `json:"error,omitempty"`
			Status gen.AlertDeliveryStatus `json:"status"`
		}{Status: gen.AlertDeliveryStatus(d.Status)}
		if d.Error != "" {
			reason := d.Error
			out.Delivery.Error = &reason
		}
	}
	return out
}
