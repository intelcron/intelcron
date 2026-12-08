// Package ports holds the monitoring context's incoming adapters: its part of the generated OpenAPI
// interface (ADR-0007, ADR-0009).
package ports

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/app/query"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// HTTP implements the monitoring operations of gen.StrictServerInterface.
type HTTP struct {
	List          query.ListQueries
	Get           query.GetQuery
	Tree          query.QueryTree
	Preview       query.PreviewSchedule
	CreateQueryUC command.CreateQuery
	NewFolder     command.CreateFolder
	Runs          query.ListRuns
	Update        command.UpdateQuery
	Delete        command.DeleteQuery
	Run           command.RunNow
	Events        query.ListEvents
	NewEvent      command.CreateEvent
	ChangeEvent   command.UpdateEvent
	RemoveEvent   command.DeleteEvent
	Views         query.ListUnifiedViews
	View          query.GetUnifiedView
	NewView       command.CreateUnifiedView
	ViewTree      query.ViewTree
	ViewEvents    query.ListViewEvents
	EditView      command.UpdateUnifiedView
	AddMembers    command.AddViewMembers
	RemoveMember  command.RemoveViewMember
	DeleteView    command.DeleteUnifiedView
}

// ListQueries handles GET /api/v1/queries.
func (h HTTP) ListQueries(
	ctx context.Context,
	req gen.ListQueriesRequestObject,
) (gen.ListQueriesResponseObject, error) {
	p := req.Params
	f := query.Filter{
		Connectors: csv(p.Connector),
		Authors:    csv(p.Author),
		Labels:     csv(p.Label),
		Statuses:   csv(p.Status),
		Folders:    csv(p.Folder),
		Search:     deref(p.Q),
		Sort:       deref(p.Sort),
	}
	if p.Page != nil {
		f.Page = *p.Page
		if f.Page == 0 {
			f.Page = -1
		}
	}
	if p.PageSize != nil {
		f.PageSize = *p.PageSize
		if f.PageSize == 0 {
			f.PageSize = -1
		}
	}
	res, err := h.List.Handle(ctx, f)
	if pr, ok := invalidField(err); ok {
		return gen.ListQueries400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.ListQueries200JSONResponse{
		Page:     res.Page,
		PageSize: res.PageSize,
		Total:    res.Total,
		Items:    make([]gen.Query, len(res.Items)),
	}
	for i, q := range res.Items {
		out.Items[i] = toQuery(q)
	}
	out.Facets.Connectors, out.Facets.Authors = facets(res.Facets.Connectors), facets(res.Facets.Authors)
	out.Facets.Labels, out.Facets.Statuses = facets(res.Facets.Labels), facets(res.Facets.Statuses)
	return out, nil
}

// CreateQuery handles POST /api/v1/queries.
func (h HTTP) CreateQuery(
	ctx context.Context,
	req gen.CreateQueryRequestObject,
) (gen.CreateQueryResponseObject, error) {
	if req.Body == nil {
		return gen.CreateQuery400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Query."),
			),
		}, nil
	}
	b := req.Body
	q := domain.Query{
		Name: b.Name, Connector: string(b.Connector), QueryString: b.Query,
		Schedule: domain.Schedule{Kind: domain.ScheduleKind(b.Schedule.Kind), Value: b.Schedule.Value},
	}
	if b.TrackedTypes != nil {
		for _, t := range *b.TrackedTypes {
			q.TrackedTypes = append(q.TrackedTypes, string(t))
		}
	}
	if b.Description != nil {
		q.Description = *b.Description
	}
	if b.Labels != nil {
		q.Labels = *b.Labels
	}
	if b.FolderID != nil {
		q.FolderID = b.FolderID.String()
	}
	if b.Status != nil {
		q.Status = domain.Status(*b.Status)
	}
	if b.MaxResults != nil {
		q.MaxResults = *b.MaxResults
	}
	if b.Confidence != nil {
		q.Confidence = domain.Confidence(*b.Confidence)
	}
	if b.Tlp != nil {
		q.TLP = domain.TLP(*b.Tlp)
	}
	created, err := h.CreateQueryUC.Handle(ctx, q)
	if pr, ok := invalidField(err); ok {
		return gen.CreateQuery400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	if err != nil {
		return nil, err
	}
	full, err := h.Get.Handle(ctx, created.ID) // with the author's name
	if err != nil {
		return nil, err
	}
	return gen.CreateQuery201JSONResponse(toQuery(full)), nil
}

// GetQuery handles GET /api/v1/queries/{queryId}.
func (h HTTP) GetQuery(ctx context.Context, req gen.GetQueryRequestObject) (gen.GetQueryResponseObject, error) {
	q, err := h.Get.Handle(ctx, req.QueryID.String())
	if errors.Is(err, domain.ErrNotFound) {
		return gen.GetQuery404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "No such Query."),
			),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.GetQuery200JSONResponse{Body: toQuery(q), Headers: gen.GetQuery200ResponseHeaders{ETag: etag(q)}}, nil
}

// UpdateQuery handles PATCH /api/v1/queries/{queryId}.
func (h HTTP) UpdateQuery(
	ctx context.Context,
	req gen.UpdateQueryRequestObject,
) (gen.UpdateQueryResponseObject, error) {
	if req.Params.IfMatch == nil || strings.TrimSpace(*req.Params.IfMatch) == "" {
		return gen.UpdateQuery428ApplicationProblemPlusJSONResponse(
			problem(http.StatusPreconditionRequired, "Send If-Match with the Query's ETag."),
		), nil
	}
	if req.Body == nil {
		return gen.UpdateQuery400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the changes."),
			),
		}, nil
	}
	b := req.Body
	c := domain.QueryChange{
		Name:        b.Name,
		Description: b.Description,
		QueryString: b.Query,
		Labels:      b.Labels,
		FolderID:    b.FolderID,
		MaxResults:  b.MaxResults,
	}
	if b.Schedule != nil {
		c.Schedule = &domain.Schedule{Kind: domain.ScheduleKind(b.Schedule.Kind), Value: b.Schedule.Value}
	}
	if b.TrackedTypes != nil {
		types := make([]string, len(*b.TrackedTypes))
		for i, t := range *b.TrackedTypes {
			types[i] = string(t)
		}
		c.TrackedTypes = &types
	}
	if b.Status != nil {
		s := domain.Status(*b.Status)
		c.Status = &s
	}
	if b.Confidence != nil {
		v := domain.Confidence(*b.Confidence)
		c.Confidence = &v
	}
	if b.Tlp != nil {
		v := domain.TLP(*b.Tlp)
		c.TLP = &v
	}
	_, err := h.Update.Handle(ctx, req.QueryID.String(), versionOf(*req.Params.IfMatch), c)
	if pr, ok := invalidField(err); ok {
		return gen.UpdateQuery400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.UpdateQuery404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Query.")), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.UpdateQuery403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only the Query's author or an Admin can change it."),
		), nil
	case errors.Is(err, domain.ErrVersionMismatch):
		return gen.UpdateQuery412ApplicationProblemPlusJSONResponse(
			problem(
				http.StatusPreconditionFailed,
				"This Query was changed meanwhile. Reload to see the latest version.",
			),
		), nil
	case err != nil:
		return nil, err
	}
	full, err := h.Get.Handle(ctx, req.QueryID.String()) // with the author's name and next Run
	if err != nil {
		return nil, err
	}
	return gen.UpdateQuery200JSONResponse{
		Body:    toQuery(full),
		Headers: gen.UpdateQuery200ResponseHeaders{ETag: etag(full)},
	}, nil
}

// etag is a Query's version as a strong HTTP entity tag.
func etag(q domain.Query) *string {
	v := `"` + q.Version() + `"`
	return &v
}

// versionOf reads the version from an If-Match value ("…", W/"…" or bare).
func versionOf(ifMatch string) string {
	v := strings.TrimPrefix(strings.TrimSpace(ifMatch), "W/")
	return strings.Trim(v, `"`)
}

// GetQueryTree handles GET /api/v1/query-tree.
func (h HTTP) GetQueryTree(
	ctx context.Context,
	_ gen.GetQueryTreeRequestObject,
) (gen.GetQueryTreeResponseObject, error) {
	folders, refs, err := h.Tree.Handle(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.GetQueryTree200JSONResponse{Folders: make([]gen.Folder, len(folders))}
	for i, f := range folders {
		out.Folders[i] = toFolder(f)
	}
	out.Queries = make([]struct {
		Connector gen.ConnectorID     `json:"connector"`
		FolderID  *openapi_types.UUID `json:"folderId"`
		ID        openapi_types.UUID  `json:"id"`
		Name      string              `json:"name"`
		Status    gen.QueryStatus     `json:"status"`
	}, len(refs))
	for i, r := range refs {
		out.Queries[i].ID, _ = uuid.Parse(r.ID)
		out.Queries[i].Name, out.Queries[i].Connector, out.Queries[i].Status = r.Name, gen.ConnectorID(
			r.Connector,
		), gen.QueryStatus(r.Status)
		out.Queries[i].FolderID = optionalID(r.FolderID)
	}
	views, err := h.ViewTree.Handle(ctx)
	if err != nil {
		return nil, err
	}
	out.Views = viewRefs(views)
	return out, nil
}

// CreateFolder handles POST /api/v1/folders.
func (h HTTP) CreateFolder(
	ctx context.Context,
	req gen.CreateFolderRequestObject,
) (gen.CreateFolderResponseObject, error) {
	var name, parent string
	if req.Body != nil {
		name = req.Body.Name
		if req.Body.ParentID != nil {
			parent = req.Body.ParentID.String()
		}
	}
	f, err := h.NewFolder.Handle(ctx, name, parent)
	if pr, ok := invalidField(err); ok {
		return gen.CreateFolder400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	if errors.Is(err, domain.ErrFolderNameTaken) {
		return gen.CreateFolder409ApplicationProblemPlusJSONResponse(problem(http.StatusConflict, err.Error())), nil
	}
	if err != nil {
		return nil, err
	}
	return gen.CreateFolder201JSONResponse(toFolder(f)), nil
}

// PreviewSchedule handles POST /api/v1/schedules/preview.
func (h HTTP) PreviewSchedule(
	ctx context.Context,
	req gen.PreviewScheduleRequestObject,
) (gen.PreviewScheduleResponseObject, error) {
	var s domain.Schedule
	if req.Body != nil {
		s = domain.Schedule{Kind: domain.ScheduleKind(req.Body.Kind), Value: req.Body.Value}
	}
	queryID := ""
	if req.Params.QueryID != nil {
		queryID = req.Params.QueryID.String()
	}
	res, err := h.Preview.Handle(ctx, s, queryID)
	var invalid domain.InvalidScheduleError
	if errors.As(err, &invalid) {
		pr, _ := invalidField(domain.InvalidFieldError{Field: "/value", Reason: invalid.Reason})
		return gen.PreviewSchedule400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	next := res.Next
	if next == nil {
		next = []time.Time{} // an empty list, never null
	}
	return gen.PreviewSchedule200JSONResponse{RunsPerMonth: res.RunsPerMonth, NextRuns: next, Spread: res.Spread}, nil
}

func toQuery(q domain.Query) gen.Query {
	id, _ := uuid.Parse(q.ID)
	author, _ := uuid.Parse(q.AuthorID)
	out := gen.Query{
		ID: id, Name: q.Name, Description: q.Description, Connector: gen.ConnectorID(q.Connector),
		Query:    q.QueryString,
		Schedule: gen.Schedule{Kind: gen.ScheduleKind(q.Schedule.Kind), Value: q.Schedule.Value},
		Labels:   q.Labels, FolderID: optionalID(q.FolderID), Status: gen.QueryStatus(q.Status),
		CreatedAt: q.CreatedAt.UTC(), UpdatedAt: q.UpdatedAt.UTC(), MaxResults: q.MaxResults,
		Confidence: gen.Confidence(q.Confidence), Tlp: gen.TlpMarking(q.TLP),
	}
	if out.Labels == nil {
		out.Labels = []string{}
	}
	out.TrackedTypes = make([]gen.ObservableType, len(q.TrackedTypes))
	for i, t := range q.TrackedTypes {
		out.TrackedTypes[i] = gen.ObservableType(t)
	}
	out.Author.ID, out.Author.DisplayName = author, q.AuthorName
	if q.LastRunAt != nil {
		last := q.LastRunAt.UTC()
		out.LastRunAt = &last
	}
	if q.NextRunAt != nil {
		next := q.NextRunAt.UTC()
		out.NextRunAt = &next
	}
	return out
}

func toFolder(f domain.Folder) gen.Folder {
	id, _ := uuid.Parse(f.ID)
	return gen.Folder{ID: id, Name: f.Name, ParentID: optionalID(f.ParentID)}
}

func facets(values []query.FacetValue) []gen.FacetValue {
	out := make([]gen.FacetValue, len(values))
	for i, v := range values {
		out[i] = gen.FacetValue{Value: v.Value, Label: v.Label, Count: v.Count}
	}
	return out
}

func optionalID(s string) *openapi_types.UUID {
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}

// csv splits a comma-separated filter (ADR-0009) into its non-empty values.
func csv(s *string) []string {
	if s == nil {
		return nil
	}
	var out []string
	for _, v := range strings.Split(*s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

func problem(status int, detail string) gen.Problem {
	return gen.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: &detail}
}

// invalidField turns a domain.InvalidFieldError into a 400 problem with a pointer (ADR-0009).
func invalidField(err error) (gen.ProblemApplicationProblemPlusJSONResponse, bool) {
	var invalid domain.InvalidFieldError
	if !errors.As(err, &invalid) {
		return gen.ProblemApplicationProblemPlusJSONResponse{}, false
	}
	p := problem(http.StatusBadRequest, invalid.Reason)
	p.Errors = &[]struct {
		Detail  string `json:"detail"`
		Pointer string `json:"pointer"`
	}{{Pointer: invalid.Field, Detail: invalid.Reason}}
	return gen.ProblemApplicationProblemPlusJSONResponse(p), true
}

// ListRuns handles GET /api/v1/queries/{queryId}/runs.
func (h HTTP) ListRuns(ctx context.Context, req gen.ListRunsRequestObject) (gen.ListRunsResponseObject, error) {
	var page, size int
	if req.Params.Page != nil {
		page = max(*req.Params.Page, -1)
		if page == 0 {
			page = -1
		}
	}
	if req.Params.PageSize != nil {
		size = *req.Params.PageSize
		if size == 0 {
			size = -1
		}
	}
	res, err := h.Runs.Handle(ctx, req.QueryID.String(), page, size)
	if pr, ok := invalidField(err); ok {
		return gen.ListRuns400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	if errors.Is(err, domain.ErrNotFound) {
		return gen.ListRuns404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Query.")), nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.ListRuns200JSONResponse{
		Page:     res.Page,
		PageSize: res.PageSize,
		Total:    res.Total,
		Items:    make([]gen.Run, len(res.Items)),
	}
	for i, r := range res.Items {
		out.Items[i] = toRun(r)
	}
	return out, nil
}

// RunNow handles POST /api/v1/queries/{queryId}/runs.
func (h HTTP) RunNow(ctx context.Context, req gen.RunNowRequestObject) (gen.RunNowResponseObject, error) {
	run, err := h.Run.Handle(ctx, req.QueryID.String(), strings.TrimSpace(req.Params.IdempotencyKey))
	if pr, ok := invalidField(err); ok {
		return gen.RunNow400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	var cannot domain.CannotRunError
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.RunNow404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Query.")), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.RunNow403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only the Query's author or an Admin can run it."),
		), nil
	case errors.Is(err, domain.ErrRunActive):
		return gen.RunNow409ApplicationProblemPlusJSONResponse(
			problem(http.StatusConflict, "A Run of this Query is already queued or running."),
		), nil
	case errors.As(err, &cannot):
		return gen.RunNow409ApplicationProblemPlusJSONResponse(problem(http.StatusConflict, cannot.Reason)), nil
	case err != nil:
		return nil, err
	}
	return gen.RunNow202JSONResponse(toRun(run)), nil
}

func toRun(r domain.Run) gen.Run {
	id, _ := uuid.Parse(r.ID)
	trigger := gen.RunTrigger(r.Trigger)
	if trigger == "" {
		trigger = gen.RunTriggerSchedule
	}
	run := gen.Run{
		ID:                id,
		ScheduledFor:      r.ScheduledFor.UTC(),
		Status:            gen.RunStatus(r.Status),
		PagesDone:         r.PagesDone,
		Results:           r.Results,
		TotalAvailable:    r.TotalAvailable,
		Capped:            r.Capped,
		Partial:           r.Partial,
		QuotaUsed:         r.QuotaUsed,
		FailedPage:        r.FailedPage,
		UniqueObservables: r.UniqueObservables,
		NewObservables:    r.NewObservables,
		StartedAt:         utc(r.StartedAt),
		FinishedAt:        utc(r.FinishedAt),
		Trigger:           trigger,
	}
	if r.ErrorReason != "" {
		reason := r.ErrorReason
		run.ErrorReason = &reason
	}
	return run
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}

// ListEvents handles GET /api/v1/queries/{queryId}/events.
func (h HTTP) ListEvents(ctx context.Context, req gen.ListEventsRequestObject) (gen.ListEventsResponseObject, error) {
	events, err := h.Events.Handle(ctx, req.QueryID.String())
	if errors.Is(err, domain.ErrNotFound) {
		return gen.ListEvents404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "No such Query."),
			),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.ListEvents200JSONResponse{Items: make([]gen.Event, len(events))}
	for i, e := range events {
		out.Items[i] = toEvent(e)
	}
	return out, nil
}

// CreateEvent handles POST /api/v1/queries/{queryId}/events.
func (h HTTP) CreateEvent(
	ctx context.Context,
	req gen.CreateEventRequestObject,
) (gen.CreateEventResponseObject, error) {
	if req.Body == nil {
		return gen.CreateEvent400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Event."),
			),
		}, nil
	}
	b := req.Body
	e := domain.Event{Name: b.Name, At: b.Date, Category: domain.EventCategory(b.Category)}
	if b.URL != nil {
		e.URL = *b.URL
	}
	if b.Note != nil {
		e.Note = *b.Note
	}
	id, err := h.NewEvent.Handle(ctx, req.QueryID.String(), e)
	if pr, ok := invalidField(err); ok {
		return gen.CreateEvent400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.CreateEvent404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Query.")), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.CreateEvent403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only the Query's author or an Admin can change its Events."),
		), nil
	case err != nil:
		return nil, err
	}
	saved, err := h.eventByID(ctx, req.QueryID.String(), id)
	if err != nil {
		return nil, err
	}
	return gen.CreateEvent201JSONResponse(saved), nil
}

// UpdateEvent handles PATCH /api/v1/queries/{queryId}/events/{eventId}.
func (h HTTP) UpdateEvent(
	ctx context.Context,
	req gen.UpdateEventRequestObject,
) (gen.UpdateEventResponseObject, error) {
	if req.Body == nil {
		return gen.UpdateEvent400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the changes."),
			),
		}, nil
	}
	b := req.Body
	c := domain.EventChange{Name: b.Name, URL: b.URL, Note: b.Note}
	c.At = b.Date
	if b.Category != nil {
		cat := domain.EventCategory(*b.Category)
		c.Category = &cat
	}
	err := h.ChangeEvent.Handle(ctx, req.QueryID.String(), req.EventID.String(), c)
	if pr, ok := invalidField(err); ok {
		return gen.UpdateEvent400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.UpdateEvent404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Event.")), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.UpdateEvent403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only the Query's author or an Admin can change its Events."),
		), nil
	case err != nil:
		return nil, err
	}
	saved, err := h.eventByID(ctx, req.QueryID.String(), req.EventID.String())
	if err != nil {
		return nil, err
	}
	return gen.UpdateEvent200JSONResponse(saved), nil
}

// DeleteEvent handles DELETE /api/v1/queries/{queryId}/events/{eventId}.
func (h HTTP) DeleteEvent(
	ctx context.Context,
	req gen.DeleteEventRequestObject,
) (gen.DeleteEventResponseObject, error) {
	err := h.RemoveEvent.Handle(ctx, req.QueryID.String(), req.EventID.String())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.DeleteEvent404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Event.")), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.DeleteEvent403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, "Only the Query's author or an Admin can change its Events."),
			),
		}, nil
	case err != nil:
		return nil, err
	}
	return gen.DeleteEvent204Response{}, nil
}

// eventByID returns one Event as the list shows it (with its exposure change).
func (h HTTP) eventByID(ctx context.Context, queryID, id string) (gen.Event, error) {
	events, err := h.Events.Handle(ctx, queryID)
	if err != nil {
		return gen.Event{}, err
	}
	for _, e := range events {
		if e.ID == id {
			return toEvent(e), nil
		}
	}
	return gen.Event{}, domain.ErrNotFound
}

func toEvent(e domain.Event) gen.Event {
	id, _ := uuid.Parse(e.ID)
	out := gen.Event{
		ID: id, Name: e.Name, Date: e.At.UTC(), Category: gen.EventCategory(e.Category),
		CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC(),
	}
	if e.URL != "" {
		u := e.URL
		out.URL = &u
	}
	if e.Note != "" {
		n := e.Note
		out.Note = &n
	}
	if x := e.Exposure; x != nil {
		out.Exposure = &struct {
			After  float32 `json:"after"`
			Before float32 `json:"before"`
			Pct    int     `json:"pct"`
		}{After: float32(x.After), Before: float32(x.Before), Pct: x.Pct}
	}
	return out
}

// DeleteQuery handles DELETE /api/v1/queries/{queryId}: a soft delete (docs/PRODUCT.md: Query).
func (h HTTP) DeleteQuery(
	ctx context.Context,
	req gen.DeleteQueryRequestObject,
) (gen.DeleteQueryResponseObject, error) {
	err := h.Delete.Handle(ctx, req.QueryID.String())
	switch {
	case err == nil:
		return gen.DeleteQuery204Response{}, nil
	case errors.Is(err, domain.ErrNotFound):
		return gen.DeleteQuery404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Query.")), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.DeleteQuery403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, "Only the Query's author or an Admin can delete it."),
			),
		}, nil
	}
	return nil, err
}
