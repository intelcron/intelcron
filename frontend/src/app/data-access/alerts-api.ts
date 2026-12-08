import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { acknowledgeQueryAlerts } from '../api/generated/fn/alerting/acknowledge-query-alerts';
import { listQueryAlerts } from '../api/generated/fn/alerting/list-query-alerts';
import type { AcknowledgeAlerts } from '../api/generated/models/acknowledge-alerts';
import type { Alert } from '../api/generated/models/alert';
import type { AlertList } from '../api/generated/models/alert-list';
import type { AlertStatus } from '../api/generated/models/alert-status';
import { toApiError } from './api-error';

export type { Alert, AlertList, AlertStatus };

/** The Alerts tab's page size. */
export const ALERTS_PAGE_SIZE = 25;

/** Which Alerts of a Query to list. */
export interface AlertQuery {
  status?: AlertStatus;
  page?: number;
  pageSize?: number;
}

/**
 * Data access for the Alerts a Query's rules fired (alerting, ADR-0009): a page, newest first, with how many are
 * open; acknowledging some or all open ones (the Query's author and Admins) rejects with ApiError.
 */
@Injectable({ providedIn: 'root' })
export class AlertsApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  list(queryId: string, q: AlertQuery = {}): Observable<AlertList> {
    return listQueryAlerts(this.http, this.config.rootUrl, { queryId, ...q }).pipe(
      map((r) => r.body),
    );
  }

  /** Returns how many were acknowledged. */
  acknowledge(queryId: string, which: AcknowledgeAlerts): Promise<number> {
    return firstValueFrom(
      acknowledgeQueryAlerts(this.http, this.config.rootUrl, { queryId, body: which }).pipe(
        map((r) => r.body.acknowledged),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
  }
}
