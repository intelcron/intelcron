import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { createFolder } from '../api/generated/fn/monitoring/create-folder';
import { createQuery } from '../api/generated/fn/monitoring/create-query';
import { getQuery } from '../api/generated/fn/monitoring/get-query';
import { updateQuery } from '../api/generated/fn/monitoring/update-query';
import { deleteQuery } from '../api/generated/fn/monitoring/delete-query';
import { getQueryTree } from '../api/generated/fn/monitoring/get-query-tree';
import { listQueries, type ListQueries$Params } from '../api/generated/fn/monitoring/list-queries';
import { listRuns } from '../api/generated/fn/monitoring/list-runs';
import { runNow } from '../api/generated/fn/monitoring/run-now';
import { previewSchedule } from '../api/generated/fn/monitoring/preview-schedule';
import type { Folder } from '../api/generated/models/folder';
import type { NewQuery } from '../api/generated/models/new-query';
import type { Query } from '../api/generated/models/query';
import type { QueryChange } from '../api/generated/models/query-change';
import type { QueryList } from '../api/generated/models/query-list';
import type { QueryTree } from '../api/generated/models/query-tree';
import type { Run } from '../api/generated/models/run';
import type { RunList } from '../api/generated/models/run-list';
import type { Schedule } from '../api/generated/models/schedule';
import type { SchedulePreview } from '../api/generated/models/schedule-preview';
import { type ApiError, toApiError } from './api-error';

export type {
  ApiError,
  Folder,
  ListQueries$Params,
  NewQuery,
  Query,
  QueryChange,
  QueryList,
  QueryTree,
  Run,
  RunList,
  Schedule,
  SchedulePreview,
};

/** A Query and the ETag of the version it was read at. */
export interface VersionedQuery {
  query: Query;
  etag: string;
}

/**
 * Data access for Queries and Folders (monitoring, ADR-0009): the Folder tree as a shared resource (the
 * sidebar and Create Query use it), and lists, single Queries and changes as calls that reject with ApiError.
 * Creating a Query or Folder reloads the tree.
 */
@Injectable({ providedIn: 'root' })
export class QueriesApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  /** GET /api/v1/query-tree: all Folders and every Query in brief. */
  readonly tree = rxResource<QueryTree, undefined>({
    stream: () => getQueryTree(this.http, this.config.rootUrl).pipe(map((r) => r.body)),
  });

  /** GET /api/v1/queries with the overview's filters (comma-separated values, as in the URL). */
  list(params: ListQueries$Params): Observable<QueryList> {
    return listQueries(this.http, this.config.rootUrl, params).pipe(map((r) => r.body));
  }

  get(queryId: string): Observable<Query> {
    return getQuery(this.http, this.config.rootUrl, { queryId }).pipe(map((r) => r.body));
  }

  /** A Query's Runs, newest first. */
  runs(queryId: string, pageSize = 50): Observable<RunList> {
    return listRuns(this.http, this.config.rootUrl, { queryId, pageSize }).pipe(map((r) => r.body));
  }

  /** A Query with its version (ETag), for a change based on it. */
  getVersioned(queryId: string): Observable<VersionedQuery> {
    return getQuery(this.http, this.config.rootUrl, { queryId }).pipe(
      map((r) => ({ query: r.body, etag: r.headers.get('ETag') ?? '' })),
    );
  }

  /** PATCH a Query based on the version it was read at; rejects with ApiError (412 when stale). */
  async update(queryId: string, change: QueryChange, etag: string): Promise<VersionedQuery> {
    const updated = await firstValueFrom(
      updateQuery(this.http, this.config.rootUrl, { queryId, 'If-Match': etag, body: change }).pipe(
        map((r) => ({ query: r.body, etag: r.headers.get('ETag') ?? '' })),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
    this.tree.reload();
    return updated;
  }

  /** Changes only the status, on the latest version (Pause / Resume). */
  async setStatus(queryId: string, status: Query['status']): Promise<Query> {
    const { etag } = await firstValueFrom(this.getVersioned(queryId));
    return (await this.update(queryId, { status }, etag)).query;
  }

  /** Deletes a Query (a soft delete: it leaves every list, its Observables stay), then reloads the tree. */
  async remove(queryId: string): Promise<void> {
    await this.call(deleteQuery(this.http, this.config.rootUrl, { queryId }));
    this.tree.reload();
  }

  /** Run now: queues a Run at once (202). A fresh Idempotency-Key per click; a retry reuses it. */
  runNow(queryId: string, idempotencyKey: string = crypto.randomUUID()): Promise<Run> {
    return this.call(
      runNow(this.http, this.config.rootUrl, { queryId, 'Idempotency-Key': idempotencyKey }),
    );
  }

  async create(query: NewQuery): Promise<Query> {
    const created = await this.call(createQuery(this.http, this.config.rootUrl, { body: query }));
    this.tree.reload();
    return created;
  }

  async createFolder(name: string, parentId: string | null): Promise<Folder> {
    const folder = await this.call(
      createFolder(this.http, this.config.rootUrl, { body: { name, parentId } }),
    );
    this.tree.reload();
    return folder;
  }

  /**
   * Runs per month and next Runs of a Schedule; rejects with ApiError (400) when it is not valid. A spread Schedule
   * (an H, all presets) has next Runs only with the id of the Query being edited (ADR-0018).
   */
  preview(schedule: Schedule, queryId?: string): Promise<SchedulePreview> {
    return this.call(
      previewSchedule(this.http, this.config.rootUrl, { body: schedule, queryId }),
    );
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
