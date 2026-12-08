import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { createEvent } from '../api/generated/fn/monitoring/create-event';
import { deleteEvent } from '../api/generated/fn/monitoring/delete-event';
import { listEvents } from '../api/generated/fn/monitoring/list-events';
import { updateEvent } from '../api/generated/fn/monitoring/update-event';
import type { Event as QueryEvent } from '../api/generated/models/event';
import type { MockEvent } from '../mock/query-events';
import { toApiError } from './api-error';

export type { QueryEvent };

/** An Event as the chart and list show it: a Date at the moment it happened (shown in local time). */
export function toTrendEvent(e: QueryEvent): MockEvent {
  return {
    id: e.id,
    name: e.name,
    date: new Date(e.date),
    category: e.category,
    url: e.url,
    note: e.note,
  };
}

/** An Event's date and time for text (chart descriptions), in the user's local time and locale. */
export function formatEventTime(date: Date): string {
  return date.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

/** Data access for a Query's Events (monitoring, ADR-0009); changes reject with ApiError. */
@Injectable({ providedIn: 'root' })
export class EventsApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  list(queryId: string): Observable<QueryEvent[]> {
    return listEvents(this.http, this.config.rootUrl, { queryId }).pipe(map((r) => r.body.items));
  }

  create(queryId: string, event: Omit<MockEvent, 'id'>): Promise<QueryEvent> {
    return this.call(
      createEvent(this.http, this.config.rootUrl, {
        queryId,
        body: {
          name: event.name,
          date: event.date.toISOString(), // UTC
          category: event.category,
          url: event.url,
          note: event.note,
        },
      }),
    );
  }

  /** Every field; an empty link or note removes it. */
  update(queryId: string, event: MockEvent): Promise<QueryEvent> {
    return this.call(
      updateEvent(this.http, this.config.rootUrl, {
        queryId,
        eventId: event.id,
        body: {
          name: event.name,
          date: event.date.toISOString(), // UTC
          category: event.category,
          url: event.url ?? '',
          note: event.note ?? '',
        },
      }),
    );
  }

  async remove(queryId: string, eventId: string): Promise<void> {
    await this.call(deleteEvent(this.http, this.config.rootUrl, { queryId, eventId }));
  }

  private call<T>(request: Observable<{ body: T }>): Promise<T> {
    return firstValueFrom(
      request.pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
  }
}
