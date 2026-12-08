import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { type CsvFile, toCsvFile } from './csv-file';
import { addViewMembers } from '../api/generated/fn/monitoring/add-view-members';
import { createUnifiedView } from '../api/generated/fn/monitoring/create-unified-view';
import { deleteUnifiedView } from '../api/generated/fn/monitoring/delete-unified-view';
import { removeViewMember } from '../api/generated/fn/monitoring/remove-view-member';
import { updateUnifiedView } from '../api/generated/fn/monitoring/update-unified-view';
import type { UnifiedViewChange } from '../api/generated/models/unified-view-change';
import type { StrictHttpResponse } from '../api/generated/strict-http-response';
import { getUnifiedView } from '../api/generated/fn/monitoring/get-unified-view';
import { getViewSummary } from '../api/generated/fn/intel/get-view-summary';
import { getViewTrend } from '../api/generated/fn/intel/get-view-trend';
import {
  exportViewObservables,
  type ExportViewObservables$Params,
} from '../api/generated/fn/intel/export-view-observables';
import {
  listViewObservables,
  type ListViewObservables$Params,
} from '../api/generated/fn/intel/list-view-observables';
import { listViewEvents } from '../api/generated/fn/monitoring/list-view-events';
import type { Event } from '../api/generated/models/event';
import type { ViewObservableQuery } from '../api/generated/models/view-observable-query';
import type { ViewSummary } from '../api/generated/models/view-summary';
import type { ViewTrend } from '../api/generated/models/view-trend';
import {
  listUnifiedViews,
  type ListUnifiedViews$Params,
} from '../api/generated/fn/monitoring/list-unified-views';
import type { NewUnifiedView } from '../api/generated/models/new-unified-view';
import type { UnifiedView } from '../api/generated/models/unified-view';
import type { UnifiedViewList } from '../api/generated/models/unified-view-list';
import type { UnifiedViewMember } from '../api/generated/models/unified-view-member';
import type { ViewObservable } from '../api/generated/models/view-observable';
import type { ViewObservableList } from '../api/generated/models/view-observable-list';
import { type ApiError, toApiError } from './api-error';
import { QueriesApi } from './queries-api';

export type {
  ApiError,
  ListUnifiedViews$Params,
  NewUnifiedView,
  UnifiedView,
  UnifiedViewChange,
  UnifiedViewList,
  UnifiedViewMember,
  ViewObservable,
  ViewObservableList,
  ListViewObservables$Params,
  ViewSummary,
  ViewTrend,
};

/** An Event of a member Query, as a Unified view shows it. */
export interface ViewEvent {
  query: ViewObservableQuery;
  event: Event;
}

/** A Unified view and the ETag of the version it was read at. */
export interface VersionedView {
  view: UnifiedView;
  etag: string;
}

const versioned = (r: StrictHttpResponse<UnifiedView>): VersionedView => ({
  view: r.body,
  etag: r.headers.get('ETag') ?? '',
});

/** At least this many member Queries (docs/PRODUCT.md: Unified view); the server checks the same. */
export const MIN_VIEW_MEMBERS = 2;
export const MAX_VIEW_MEMBERS = 50;

/**
 * Data access for Unified views (monitoring, ADR-0009): the overview list, one view with its ETag, its Observables,
 * numbers and Events; creating, changing (If-Match), adding and removing members and deleting one. Writes reload
 * the sidebar tree, where a view in a Folder shows up.
 */
@Injectable({ providedIn: 'root' })
export class UnifiedViewsApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);
  private readonly queries = inject(QueriesApi);

  /** GET /api/v1/unified-views with the overview's filters (comma-separated values, as in the URL). */
  list(params: ListUnifiedViews$Params): Observable<UnifiedViewList> {
    return listUnifiedViews(this.http, this.config.rootUrl, params).pipe(map((r) => r.body));
  }

  /** GET /api/v1/unified-views/{id}/observables with the Observables tab's filters (comma-separated values, as in the URL). */
  observables(params: ListViewObservables$Params): Observable<ViewObservableList> {
    return listViewObservables(this.http, this.config.rootUrl, params).pipe(map((r) => r.body));
  }

  /** GET /api/v1/unified-views/{viewId}/observables/export: the CSV with the tab's filters and sort. */
  exportCsv(params: ExportViewObservables$Params): Promise<CsvFile> {
    return toCsvFile(exportViewObservables(this.http, this.config.rootUrl, params));
  }

  /** Key numbers and who found what. */
  summary(viewId: string): Observable<ViewSummary> {
    return getViewSummary(this.http, this.config.rootUrl, { viewId }).pipe(map((r) => r.body));
  }

  /** Distinct and new Observables per UTC day; `from` and `to` are YYYY-MM-DD, both inclusive. */
  trend(viewId: string, from: string, to: string): Observable<ViewTrend> {
    return getViewTrend(this.http, this.config.rootUrl, { viewId, from, to }).pipe(
      map((r) => r.body),
    );
  }

  /** The member Queries' Events, by date. */
  events(viewId: string): Observable<ViewEvent[]> {
    return listViewEvents(this.http, this.config.rootUrl, { viewId }).pipe(
      map((r) => r.body.items),
    );
  }

  /** A Unified view with its version (ETag), for a change based on it. */
  get(viewId: string): Observable<VersionedView> {
    return getUnifiedView(this.http, this.config.rootUrl, { viewId }).pipe(map(versioned));
  }

  /** Renames or moves a view; rejects with ApiError (400 names the field, 412 when changed meanwhile). */
  update(viewId: string, change: UnifiedViewChange, etag: string): Promise<VersionedView> {
    return this.write(
      updateUnifiedView(this.http, this.config.rootUrl, {
        viewId,
        'If-Match': etag,
        body: change,
      }).pipe(map(versioned)),
    );
  }

  /** Adds member Queries; their existing Observables count as already seen. */
  addMembers(viewId: string, queryIds: string[]): Promise<VersionedView> {
    return this.write(
      addViewMembers(this.http, this.config.rootUrl, { viewId, body: { queryIds } }).pipe(
        map(versioned),
      ),
    );
  }

  /** Takes a Query out of the view (it keeps running); 409 below 2 members. */
  removeMember(viewId: string, queryId: string): Promise<VersionedView> {
    return this.write(
      removeViewMember(this.http, this.config.rootUrl, { viewId, queryId }).pipe(map(versioned)),
    );
  }

  /** Deletes the view (not its Queries); cannot be undone. */
  async delete(viewId: string): Promise<void> {
    await this.write(
      deleteUnifiedView(this.http, this.config.rootUrl, { viewId }).pipe(map(() => undefined)),
    );
  }

  private async write<T>(request: Observable<T>): Promise<T> {
    const out = await firstValueFrom(
      request.pipe(catchError((e: unknown) => throwError(() => toApiError(e)))),
    );
    this.queries.tree.reload();
    return out;
  }

  /** Creates a Unified view; rejects with ApiError (400 names the field). */
  async create(view: NewUnifiedView): Promise<UnifiedView> {
    const created = await firstValueFrom(
      createUnifiedView(this.http, this.config.rootUrl, { body: view }).pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
    this.queries.tree.reload();
    return created;
  }
}
