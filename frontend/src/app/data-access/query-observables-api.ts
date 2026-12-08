import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { type CsvFile, toCsvFile } from './csv-file';
import {
  exportQueryObservables,
  type ExportQueryObservables$Params,
} from '../api/generated/fn/intel/export-query-observables';
import {
  listQueryObservables,
  type ListQueryObservables$Params,
} from '../api/generated/fn/intel/list-query-observables';
import { markFalsePositives } from '../api/generated/fn/intel/mark-false-positives';
import { unmarkFalsePositives } from '../api/generated/fn/intel/unmark-false-positives';
import type { FalsePositiveMark } from '../api/generated/models/false-positive-mark';
import type { ObservableRef } from '../api/generated/models/observable-ref';
import type { MarkFalsePositives } from '../api/generated/models/mark-false-positives';
import type { QueryObservable } from '../api/generated/models/query-observable';
import { toApiError } from './api-error';
import type { QueryObservableList } from '../api/generated/models/query-observable-list';

export type {
  FalsePositiveMark,
  ObservableRef,
  ListQueryObservables$Params,
  MarkFalsePositives,
  QueryObservable,
  QueryObservableList,
};

/** Data access for a Query's Observables (intel, ADR-0009). */
@Injectable({ providedIn: 'root' })
export class QueryObservablesApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  /** GET /api/v1/queries/{queryId}/observables: one page with filters, plus facet counts. */
  list(params: ListQueryObservables$Params): Observable<QueryObservableList> {
    return listQueryObservables(this.http, this.config.rootUrl, params).pipe(map((r) => r.body));
  }

  /** GET /api/v1/queries/{queryId}/observables/export: the CSV with the tab's filters and sort. */
  exportCsv(params: ExportQueryObservables$Params): Promise<CsvFile> {
    return toCsvFile(exportQueryObservables(this.http, this.config.rootUrl, params));
  }

  /** Marks Observables of a Query as False positives (for the Query, or the Organization with scope org). */
  mark(queryId: string, body: MarkFalsePositives): Promise<void> {
    return this.call(markFalsePositives(this.http, this.config.rootUrl, { queryId, body }));
  }

  /** Removes the marks that apply to these Observables on the Query (its own and the Organization's). */
  unmark(queryId: string, observables: ObservableRef[]): Promise<void> {
    return this.call(
      unmarkFalsePositives(this.http, this.config.rootUrl, { queryId, body: { observables } }),
    );
  }

  private async call(request: Observable<unknown>): Promise<void> {
    await firstValueFrom(request.pipe(catchError((e: unknown) => throwError(() => toApiError(e)))));
  }
}
