package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/intelcron/intelcron/internal/monitoring/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/app/query"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
)

var (
	_ command.EventStore = Store{}
	_ query.EventReader  = Store{}
)

// ids parses an Organization, Query and (optional) Event id; a bad Query or Event id is "not found".
func ids(orgID, queryID, eventID string) (oid, qid, eid pgtype.UUID, err error) {
	if oid, err = toUUID(orgID); err != nil {
		return
	}
	if qid, err = toUUID(queryID); err != nil {
		err = domain.ErrNotFound
		return
	}
	if eventID != "" {
		if eid, err = toUUID(eventID); err != nil {
			err = domain.ErrNotFound
		}
	}
	return
}

// ListEvents implements query.EventReader.
func (s Store) ListEvents(ctx context.Context, orgID, queryID string) ([]domain.Event, error) {
	oid, qid, _, err := ids(orgID, queryID, "")
	if err != nil {
		return nil, err
	}
	rows, err := s.q().ListEvents(ctx, db.ListEventsParams{OrgID: oid, QueryID: qid})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Event, len(rows))
	for i, r := range rows {
		out[i] = domain.Event{
			ID: uuidString(r.ID), OrgID: orgID, QueryID: queryID, Name: r.Name, At: r.OccurredAt.Time,
			Category: domain.EventCategory(r.Category), URL: deref(r.Url), Note: deref(r.Note),
			Exposure:  domain.ExposureOf(int(r.RunsBefore), r.AvgBefore, int(r.RunsAfter), r.AvgAfter),
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}
	}
	return out, nil
}

// Event implements command.EventStore.
func (s Store) Event(ctx context.Context, orgID, queryID, id string) (domain.Event, error) {
	oid, qid, eid, err := ids(orgID, queryID, id)
	if err != nil {
		return domain.Event{}, err
	}
	r, err := s.q().EventByID(ctx, db.EventByIDParams{OrgID: oid, QueryID: qid, ID: eid})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Event{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Event{}, err
	}
	return domain.Event{
		ID: id, OrgID: orgID, QueryID: queryID, Name: r.Name, At: r.OccurredAt.Time,
		Category: domain.EventCategory(r.Category), URL: deref(r.Url), Note: deref(r.Note),
	}, nil
}

// CreateEvent implements command.EventStore.
func (s Store) CreateEvent(ctx context.Context, e domain.Event, createdBy string) (string, error) {
	oid, qid, _, err := ids(e.OrgID, e.QueryID, "")
	if err != nil {
		return "", err
	}
	uid, err := toUUID(createdBy)
	if err != nil {
		return "", err
	}
	id, err := s.q().CreateEvent(ctx, db.CreateEventParams{
		OrgID: oid, QueryID: qid, Name: e.Name, OccurredAt: instant(e.At), Category: string(e.Category),
		Url: optional(e.URL), Note: optional(e.Note), CreatedBy: uid,
	})
	if err != nil {
		return "", err
	}
	return uuidString(id), nil
}

// UpdateEvent implements command.EventStore.
func (s Store) UpdateEvent(ctx context.Context, e domain.Event) error {
	oid, qid, eid, err := ids(e.OrgID, e.QueryID, e.ID)
	if err != nil {
		return err
	}
	n, err := s.q().UpdateEvent(ctx, db.UpdateEventParams{
		OrgID: oid, QueryID: qid, ID: eid, Name: e.Name, OccurredAt: instant(e.At), Category: string(e.Category),
		Url: optional(e.URL), Note: optional(e.Note),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteEvent implements command.EventStore.
func (s Store) DeleteEvent(ctx context.Context, orgID, queryID, id string) error {
	oid, qid, eid, err := ids(orgID, queryID, id)
	if err != nil {
		return err
	}
	n, err := s.q().DeleteEvent(ctx, db.DeleteEventParams{OrgID: oid, QueryID: qid, ID: eid})
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func instant(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
