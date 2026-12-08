import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { map, type Observable } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { type CsvFile, toCsvFile } from './csv-file';
import { getObservableSightings } from '../api/generated/fn/intel/get-observable-sightings';
import {
  exportOrgObservables,
  type ExportOrgObservables$Params,
} from '../api/generated/fn/intel/export-org-observables';
import {
  listOrgObservables,
  type ListOrgObservables$Params,
} from '../api/generated/fn/intel/list-org-observables';
import type { ObservableSightings } from '../api/generated/models/observable-sightings';
import type { ObservableType } from '../api/generated/models/observable-type';
import type { OrgObservable } from '../api/generated/models/org-observable';
import type { OrgObservableList } from '../api/generated/models/org-observable-list';

export type { ObservableSightings, ListOrgObservables$Params, OrgObservable, OrgObservableList };

/** Data access for the Organization's Observables (intel, ADR-0009). */
@Injectable({ providedIn: 'root' })
export class OrgObservablesApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  /** GET /api/v1/observables: one page with filters, plus facet counts over all Observables. */
  list(params: ListOrgObservables$Params): Observable<OrgObservableList> {
    return listOrgObservables(this.http, this.config.rootUrl, params).pipe(map((r) => r.body));
  }

  /** GET /api/v1/observables/export: the CSV with the overview's filters and sort (rejects with ApiError, e.g. 422). */
  exportCsv(params: ExportOrgObservables$Params): Promise<CsvFile> {
    return toCsvFile(exportOrgObservables(this.http, this.config.rootUrl, params));
  }

  /** GET /api/v1/observable-sightings: the Queries that found one Observable. */
  sightings(type: ObservableType, value: string): Observable<ObservableSightings> {
    return getObservableSightings(this.http, this.config.rootUrl, { type, value }).pipe(
      map((r) => r.body),
    );
  }
}
