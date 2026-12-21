import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { exportQueryAssetMatches } from '../api/generated/fn/intel/export-query-asset-matches';
import { exportViewAssetMatches } from '../api/generated/fn/intel/export-view-asset-matches';
import { listQueryAssetMatches } from '../api/generated/fn/intel/list-query-asset-matches';
import { listViewAssetMatches } from '../api/generated/fn/intel/list-view-asset-matches';
import type { ObservableAssetMatchList } from '../api/generated/models/observable-asset-match-list';
import { toApiError } from './api-error';
import { type CsvFile, toCsvFile } from './csv-file';

export type { ObservableAssetMatch } from '../api/generated/models/observable-asset-match';
export type { ObservableAssetMatchList };

/** Whose Observables an Assets tab lists: a Query's or a Unified view's. */
export type AssetMatchScope = 'query' | 'view';

/** The Assets tab of a Query or Unified view: which Asset each Observable matches (docs/PRODUCT.md: Asset). */
@Injectable({ providedIn: 'root' })
export class AssetMatchesApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  list(
    scope: AssetMatchScope,
    id: string,
    page: number,
    pageSize: number,
  ): Observable<ObservableAssetMatchList> {
    const root = this.config.rootUrl;
    const request =
      scope === 'query'
        ? listQueryAssetMatches(this.http, root, { queryId: id, page, pageSize })
        : listViewAssetMatches(this.http, root, { viewId: id, page, pageSize });
    return request.pipe(
      map((r) => r.body),
      catchError((e: unknown) => throwError(() => toApiError(e))),
    );
  }

  /** Every row as CSV (at most 100,000; more fails with the row count). */
  exportCsv(scope: AssetMatchScope, id: string): Promise<CsvFile> {
    const root = this.config.rootUrl;
    return toCsvFile(
      scope === 'query'
        ? exportQueryAssetMatches(this.http, root, { queryId: id })
        : exportViewAssetMatches(this.http, root, { viewId: id }),
      'intelcron-asset-matches.csv',
    );
  }
}
