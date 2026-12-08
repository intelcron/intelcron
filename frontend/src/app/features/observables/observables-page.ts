import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';
import type { SortingState } from '@tanstack/angular-table';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import {
  ExportButton,
  FilterDialog,
  type FilterDialogResult,
  type FilterField,
  SearchBar,
  type SearchBarResult,
  type SearchScope,
} from 'ui';
import { type FacetValue } from '../../api/generated/models/facet-value';
import { downloadCsv } from '../../data-access/csv-file';
import { OrgObservablesApi } from '../../data-access/org-observables-api';
import { FP_FILTER_LABELS, type FpFilter } from '../../mock/false-positives';
import { OBSERVABLE_TYPE_LABELS, type ObservableType } from '../../mock/query-detail';
import { ObservableDetailsSheet } from './observable-details-sheet';
import { OBSERVABLES_PAGE_SIZE, type ObservableRow, ObservablesTable } from './observables-table';

const list = (param: string | undefined): string[] =>
  param ? param.split(',').filter(Boolean) : [];
const DEFAULT_SORT = 'lastSeen.desc';
const FILTER_KEYS = ['connector', 'found', 'seen', 'label', 'fp'] as const;
const DEFAULT_SEARCH_TYPE: ObservableType = 'ip';
const SEARCH_EXAMPLES: Record<ObservableType, string> = {
  ip: 'IP address, e.g. 198.51.100.7',
  domain: 'Domain, e.g. example.org',
  url: 'URL, e.g. https://example.org/login',
  hash: 'MD5, SHA-1 or SHA-256 hash',
  asn: 'ASN, e.g. AS1136',
  port: 'Port/service, e.g. 502/tcp',
};
/** The search bar's types: a search always looks in exactly one type (the API requires it). */
const SEARCH_SCOPES: SearchScope[] = (Object.keys(OBSERVABLE_TYPE_LABELS) as ObservableType[]).map(
  (t) => ({ value: t, label: OBSERVABLE_TYPE_LABELS[t], placeholder: SEARCH_EXAMPLES[t] }),
);

/**
 * Observables overview: every unique Observable (by type + value) across all Queries of the Organization, with Type, number
 * of Queries, first seen and last observed, from the API (paged and sorted by the server). An always-visible search bar
 * searches the values of one Observable type (IP by default), only on its button or Enter; the Filters dialog has
 * Connector, Found in, Last observed, Label and False positives. Search (`type` + `q`), filters, sorting and page live
 * in the URL. Clicking an
 * Observable opens a side panel with the Queries that found it and their False positive marks. False positives (marked
 * for the Organization, or by every Query that found them) are hidden by default.
 */
@Component({
  selector: 'app-observables-page',
  imports: [
    HlmButtonImports,
    HlmCardImports,
    ExportButton,
    FilterDialog,
    SearchBar,
    ObservablesTable,
    ObservableDetailsSheet,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section hlmCard class="mx-auto max-w-7xl" aria-labelledby="observables-title">
      <div hlmCardHeader class="flex flex-row flex-wrap items-start justify-between gap-4">
        <div class="space-y-1.5">
          <h2 hlmCardTitle id="observables-title">All Observables</h2>
          <p hlmCardDescription aria-live="polite">
            {{ summary() }}
            @if (hiddenFp(); as hidden) {
              · {{ hidden }} false {{ hidden === 1 ? 'positive' : 'positives' }} hidden
              <button
                hlmBtn
                variant="link"
                size="sm"
                type="button"
                class="h-auto px-1"
                (click)="updateParams({ fp: 'include', page: null })"
              >
                Show
              </button>
            }
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <ui-export-button
            hint="One row per Query that found each Observable, with the current search, filters and sort (at most 100,000 rows)"
            [busy]="exporting()"
            [disabled]="!pageData()?.total"
            (export)="exportCsv()"
          />
          <ui-filter-dialog
            title="Filter Observables"
            [fields]="filterFields()"
            [values]="filterValues()"
            (applied)="applyFilters($event)"
          />
        </div>
      </div>

      <div hlmCardContent class="space-y-4">
        <ui-search-bar
          label="Search Observables"
          scopeLabel="Observable type"
          [scopes]="searchScopes"
          [scope]="searchType()"
          [query]="q() ?? ''"
          (searched)="search($event)"
        />
        @if (observables.error()) {
          <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
            <p>The Observables could not be loaded.</p>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="observables.reload()">
              Try again
            </button>
          </div>
        } @else if (pageData(); as p) {
          <app-observables-table
            [rows]="rows()"
            [total]="p.total"
            [sorting]="sorting()"
            [pageIndex]="pageIndex()"
            [selectedKey]="selected()?.key ?? null"
            (sortingChange)="setSorting($event)"
            (pageIndexChange)="setPage($event)"
            (open)="selected.set($event)"
          >
            <span empty>
              @if (hasFilters()) {
                No Observables match these filters.
                <button
                  hlmBtn
                  variant="link"
                  size="sm"
                  type="button"
                  class="px-1"
                  (click)="clearFilters()"
                >
                  Clear filters
                </button>
              } @else {
                No Observables yet. They appear here once Queries have complete Runs.
              }
            </span>
          </app-observables-table>
        } @else {
          <p class="text-muted-foreground text-sm" aria-live="polite">Loading Observables…</p>
        }
      </div>
    </section>

    <app-observable-details-sheet [observable]="selected()" (closed)="selected.set(null)" />
  `,
})
export class ObservablesPage {
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly api = inject(OrgObservablesApi);

  /** Query params (withComponentInputBinding): comma-separated filters, `sort=column.dir`, 1-based `page`. */
  readonly q = input<string>();
  readonly type = input<string>();
  readonly connector = input<string>();
  readonly found = input<string>();
  readonly seen = input<string>();
  readonly label = input<string>();
  /** False positives: `include` or `only` (default: hide). */
  readonly fp = input<string>();
  readonly sort = input<string>();
  readonly page = input<string>();

  protected readonly searchScopes = SEARCH_SCOPES;
  /** The searched type from the URL, else IP. */
  protected readonly searchType = computed(() => {
    const t = this.type();
    return SEARCH_SCOPES.some((s) => s.value === t) ? (t as ObservableType) : DEFAULT_SEARCH_TYPE;
  });

  protected readonly selected = signal<ObservableRow | null>(null);
  protected readonly exporting = signal(false);
  /** 0-based page index from the 1-based `page` param. */
  protected readonly pageIndex = computed(() => Math.max(1, Number(this.page()) || 1) - 1);

  /** The search, filters and sort from the URL, as the list and the export take them. */
  private readonly filterParams = computed(() => ({
    // A search always has exactly one type; without a search the list has every type.
    type: this.q()?.trim() ? this.searchType() : undefined,
    connector: this.connector() || undefined,
    found: this.found() || undefined,
    lastSeen: this.seen() || undefined,
    label: this.label() || undefined,
    fp: this.fpFilter() === 'hide' ? undefined : this.fpFilter(),
    q: this.q() || undefined,
    sort: this.sort() || undefined,
  }));

  protected readonly observables = rxResource({
    params: () => ({
      ...this.filterParams(),
      page: this.pageIndex() + 1,
      pageSize: OBSERVABLES_PAGE_SIZE,
    }),
    stream: ({ params }) => this.api.list(params),
  });
  protected readonly pageData = computed(() =>
    this.observables.hasValue() ? this.observables.value() : undefined,
  );

  protected readonly rows = computed<ObservableRow[]>(() =>
    (this.pageData()?.items ?? []).map((i) => ({
      key: `${i.type}:${i.value}`,
      type: i.type,
      value: i.value,
      queries: i.queries,
      firstSeen: new Date(i.firstSeen),
      lastSeen: new Date(i.lastSeen),
      falsePositive: i.falsePositive,
    })),
  );
  protected readonly fpFilter = computed<FpFilter>(() =>
    this.fp() === 'include' || this.fp() === 'only' ? (this.fp() as FpFilter) : 'hide',
  );
  /** False positives left out by the default "Hide". */
  protected readonly hiddenFp = computed(() =>
    this.fpFilter() === 'hide' ? (this.pageData()?.falsePositives ?? 0) : 0,
  );

  /** All Observables of the Organization (the type facets count every Observable once). */
  private readonly allCount = computed(() =>
    (this.pageData()?.facets.types ?? []).reduce((n, f) => n + f.count, 0),
  );
  protected readonly hasFilters = computed(
    () => !!this.q()?.trim() || FILTER_KEYS.some((k) => !!this.filterParam(k)),
  );
  protected readonly summary = computed(() => {
    const p = this.pageData();
    if (!p) {
      return 'Every unique Observable found by the Queries of your Organization.';
    }
    return this.hasFilters()
      ? `${p.total.toLocaleString('en')} of ${this.allCount().toLocaleString('en')} Observables`
      : `${this.allCount().toLocaleString('en')} Observables`;
  });

  protected readonly filterFields = computed<FilterField[]>(() => {
    const f = this.pageData()?.facets;
    const options = (values: readonly FacetValue[] | undefined) =>
      (values ?? []).map((v) => ({ value: v.value, label: v.label, count: v.count }));
    return [
      { key: 'connector', label: 'Connector', options: options(f?.connectors) },
      { key: 'found', label: 'Found in', options: options(f?.found) },
      { key: 'seen', label: 'Last observed', options: options(f?.lastSeen) },
      { key: 'label', label: 'Label (of the Queries that found it)', options: options(f?.labels) },
      {
        key: 'fp',
        label: 'False positives',
        single: { defaultValue: 'hide' },
        options: (Object.keys(FP_FILTER_LABELS) as FpFilter[]).map((v) => ({
          value: v,
          label: FP_FILTER_LABELS[v],
          count: v === 'only' ? (this.pageData()?.falsePositives ?? 0) : undefined,
        })),
      },
    ];
  });

  protected readonly filterValues = computed(() =>
    Object.fromEntries(FILTER_KEYS.map((k) => [k, list(this.filterParam(k))])),
  );

  protected readonly sorting = computed<SortingState>(() => {
    const [id, dir] = (this.sort() || DEFAULT_SORT).split('.');
    return [{ id, desc: dir !== 'asc' }];
  });

  private filterParam(key: (typeof FILTER_KEYS)[number]): string | undefined {
    return {
      connector: this.connector,
      found: this.found,
      seen: this.seen,
      label: this.label,
      fp: this.fp,
    }[key]();
  }

  /** Downloads the Observables as CSV with the current search, filters and sort (one row per Query). */
  protected exportCsv(): Promise<void> {
    return downloadCsv(this.exporting, () => this.api.exportCsv(this.filterParams()));
  }

  /** Runs a search (button or Enter); an empty query clears it and lists every type again. */
  protected search({ scope, query }: SearchBarResult): void {
    this.updateParams({ q: query || null, type: query ? scope : null, page: null });
  }

  protected applyFilters({ values }: FilterDialogResult): void {
    const param = (key: string) => (values[key]?.length ? values[key].join(',') : null);
    this.updateParams({
      ...Object.fromEntries(FILTER_KEYS.map((k) => [k, param(k)])),
      page: null,
    });
  }

  protected clearFilters(): void {
    this.updateParams({
      q: null,
      type: null,
      ...Object.fromEntries(FILTER_KEYS.map((k) => [k, null])),
      page: null,
    });
  }

  protected setSorting(sorting: SortingState): void {
    const s = sorting[0];
    const value = s ? `${s.id}.${s.desc ? 'desc' : 'asc'}` : null;
    this.updateParams({ sort: value === DEFAULT_SORT ? null : value, page: null });
  }

  protected setPage(index: number): void {
    this.updateParams({ page: index > 0 ? String(index + 1) : null });
  }

  protected updateParams(queryParams: Record<string, string | null>): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams,
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }
}
