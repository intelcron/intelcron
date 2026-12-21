import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { bulkAssets } from '../api/generated/fn/alerting/bulk-assets';
import { createAsset } from '../api/generated/fn/alerting/create-asset';
import { deleteAsset } from '../api/generated/fn/alerting/delete-asset';
import { exportAssets, type ExportAssets$Params } from '../api/generated/fn/alerting/export-assets';
import { getAssetsSample } from '../api/generated/fn/alerting/get-assets-sample';
import { importAssets } from '../api/generated/fn/alerting/import-assets';
import { listAssets, type ListAssets$Params } from '../api/generated/fn/alerting/list-assets';
import { updateAsset } from '../api/generated/fn/alerting/update-asset';
import type { Asset } from '../api/generated/models/asset';
import type { AssetBulkAction } from '../api/generated/models/asset-bulk-action';
import type { AssetChange } from '../api/generated/models/asset-change';
import type { AssetImportResult } from '../api/generated/models/asset-import-result';
import type { AssetList } from '../api/generated/models/asset-list';
import type { AssetType } from '../api/generated/models/asset-type';
import type { NewAsset } from '../api/generated/models/new-asset';
import { ApiError, parseProblem, toApiError } from './api-error';
import { type CsvFile, toCsvFile } from './csv-file';

export type { Asset, AssetChange, AssetImportResult, AssetList, AssetType, NewAsset, CsvFile };
export type AssetExportParams = ExportAssets$Params;
export type AssetListParams = ListAssets$Params;
export type AssetBulk = AssetBulkAction['action'];
export { ApiError };

/** One refused line of an upload: its line number (1 is the header), the column (if one) and why. */
export interface AssetRowError {
  line: number;
  column?: string;
  detail: string;
}

/** An upload refused as a whole (nothing saved): the summary and the lines with errors (at most 100). */
export class AssetImportRefused extends ApiError {
  constructor(
    message: string,
    status: number,
    readonly rows: readonly AssetRowError[],
  ) {
    super(message, status);
  }
}

/** The ApiError of a failed upload: AssetImportRefused with the rows from the problem's `/rows/<line>[/<column>]`. */
export function toImportError(e: unknown): ApiError {
  const base = toApiError(e);
  if (!(e instanceof HttpErrorResponse) || e.status !== 400) {
    return base;
  }
  const problem = parseProblem(e.error);
  const rows: AssetRowError[] = [];
  for (const err of problem?.errors ?? []) {
    const match = /^\/rows\/(\d+)(?:\/(.+))?$/.exec(err.pointer);
    if (match) {
      rows.push({ line: Number(match[1]), column: match[2], detail: err.detail });
    }
  }
  return new AssetImportRefused(problem?.detail ?? base.message, e.status, rows);
}

/** Display names of the Asset types (docs/PRODUCT.md: Asset). */
export const ASSET_TYPE_LABELS: Record<AssetType, string> = {
  ip: 'IP',
  'ip-range': 'IP range',
  domain: 'Domain',
};

/**
 * Data access for Assets (alerting, ADR-0009): one page of the Organization's Assets with the filter options, and
 * changes as promises that reject with ApiError.
 */
@Injectable({ providedIn: 'root' })
export class AssetsApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  /** GET /api/v1/assets with filters, search, sort and page in the UI's URL format. */
  list(params: AssetListParams): Observable<AssetList> {
    return listAssets(this.http, this.config.rootUrl, params).pipe(map((r) => r.body));
  }

  create(asset: NewAsset): Promise<Asset> {
    return this.call(createAsset(this.http, this.config.rootUrl, { body: asset }));
  }

  update(assetId: string, change: AssetChange): Promise<Asset> {
    return this.call(updateAsset(this.http, this.config.rootUrl, { assetId, body: change }));
  }

  async remove(assetId: string): Promise<void> {
    await this.call(deleteAsset(this.http, this.config.rootUrl, { assetId }));
  }

  /** Deletes, silences or unsilences several Assets; resolves with how many changed. */
  async bulk(action: AssetBulk, ids: readonly string[]): Promise<number> {
    const r = await this.call(
      bulkAssets(this.http, this.config.rootUrl, { body: { action, ids: [...ids] } }),
    );
    return r.affected;
  }

  /** POST /api/v1/assets/import: adds and updates Assets from a CSV; rejects with AssetImportRefused (rows). */
  importCsv(csv: string): Promise<AssetImportResult> {
    return firstValueFrom(
      importAssets(this.http, this.config.rootUrl, { body: csv }).pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toImportError(e))),
      ),
    );
  }

  /** GET /api/v1/assets/export: the Assets with the page's filters, search and sort, in the upload format. */
  exportCsv(params: AssetExportParams): Promise<CsvFile> {
    return toCsvFile(exportAssets(this.http, this.config.rootUrl, params), 'intelcron-assets.csv');
  }

  /** GET /api/v1/assets/sample: one example line per Asset type. */
  sampleCsv(): Promise<CsvFile> {
    return toCsvFile(getAssetsSample(this.http, this.config.rootUrl), 'intelcron-assets-sample.csv');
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
