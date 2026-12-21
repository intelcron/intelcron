import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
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
import { CONNECTOR_LABELS } from '../../mock/query-tree';
import {
  choiceParam,
  formatSort,
  fromSorting,
  injectUrlState,
  listParam,
  pageParam,
  sortParam,
  textParam,
  toSorting,
  type UrlSort,
} from '../../routing/url-state';
import { ObservableDetailsSheet } from './observable-details-sheet';
import { assetFilterField, assetParam } from './asset-filter';
import { FOUND_IN_LABELS, LAST_SEEN_LABELS } from './observable-filters';
import { OBSERVABLES_PAGE_SIZE, type ObservableRow, ObservablesTable } from './observables-table';

/** The columns the API sorts on (`GET /observables`). */
const SORT_FIELDS = ['observable', 'type', 'queries', 'firstSeen', 'lastSeen'] as const;
const DEFAULT_SORT: UrlSort<(typeof SORT_FIELDS)[number]> = { id: 'lastSeen', desc: true };
/** The multi-value filters of the Filters dialog (False positives is a single choice). */
const LIST_FILTER_KEYS = ['connector', 'found', 'seen', 'label', 'asset'] as const;
const DEFAULT_SEARCH_TYPE: ObservableType = 'ip';
const OBSERVABLE_TYPES = Object.keys(OBSERVABLE_TYPE_LABELS) as ObservableType[];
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
                (click)="state.set({ fp: 'include' })"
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
          [query]="state.q()"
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
  private readonly api = inject(OrgObservablesApi);

  /**
   * Search (`q` in the values of one `type`; only a submitted search), filters (comma-separated values), `sort` and the
   * 1-based `page`, kept in the URL. Unknown values fall back to the defaults.
   */
  protected readonly state = injectUrlState({
    q: textParam(),
    type: choiceParam(OBSERVABLE_TYPES, DEFAULT_SEARCH_TYPE),
    connector: listParam<string>(Object.keys(CONNECTOR_LABELS)),
    found: listParam<string>(Object.keys(FOUND_IN_LABELS)),
    seen: listParam<string>(Object.keys(LAST_SEEN_LABELS)),
    label: listParam(),
    asset: listParam<string>(['match']),
    fp: choiceParam<FpFilter>(['hide', 'include', 'only'], 'hide'),
    sort: sortParam(SORT_FIELDS, DEFAULT_SORT),
    page: pageParam(),
  });

  protected readonly searchScopes = SEARCH_SCOPES;
  /** The searched type from the URL, else IP. */
  protected readonly searchType = this.state.type;

  protected readonly selected = signal<ObservableRow | null>(null);
  protected readonly exporting = signal(false);
  /** 0-based page index from the 1-based `page` param. */
  protected readonly pageIndex = computed(() => this.state.page() - 1);

  /** The search, filters and sort from the URL, as the list and the export take them. */
  private readonly filterParams = computed(() => {
    const join = (values: readonly string[]) => values.join(',') || undefined;
    const sort = this.state.sort();
    return {
      // A search always has exactly one type; without a search the list has every type.
      type: this.state.q().trim() ? this.state.type() : undefined,
      connector: join(this.state.connector()),
      found: join(this.state.found()),
      lastSeen: join(this.state.seen()),
      label: join(this.state.label()),
      fp: this.fpFilter() === 'hide' ? undefined : this.fpFilter(),
      asset: assetParam(this.state.asset()),
      q: this.state.q() || undefined,
      sort: formatSort(sort) === formatSort(DEFAULT_SORT) ? undefined : formatSort(sort),
    };
  });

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
      matchesAsset: i.matchesAsset,
    })),
  );
  protected readonly fpFilter = this.state.fp;
  /** False positives left out by the default "Hide". */
  protected readonly hiddenFp = computed(() =>
    this.fpFilter() === 'hide' ? (this.pageData()?.falsePositives ?? 0) : 0,
  );

  /** All Observables of the Organization (the type facets count every Observable once). */
  private readonly allCount = computed(() =>
    (this.pageData()?.facets.types ?? []).reduce((n, f) => n + f.count, 0),
  );
  protected readonly hasFilters = computed(
    () =>
      !!this.state.q().trim() ||
      this.fpFilter() !== 'hide' ||
      LIST_FILTER_KEYS.some((k) => this.state[k]().length > 0),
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
      assetFilterField(this.pageData()?.assetMatches),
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

  protected readonly filterValues = computed(() => ({
    ...Object.fromEntries(LIST_FILTER_KEYS.map((k) => [k, [...this.state[k]()]])),
    fp: this.fpFilter() === 'hide' ? [] : [this.fpFilter()],
  }));

  protected readonly sorting = computed<SortingState>(() => toSorting(this.state.sort()));

  constructor() {
    // An empty page past the last one (an old link, or fewer Observables now) shows the last page instead.
    effect(() => {
      const p = this.pageData();
      const last = Math.max(1, Math.ceil((p?.total ?? 0) / OBSERVABLES_PAGE_SIZE));
      if (p && !p.items.length && this.state.page() > last) {
        this.state.set({ page: last }, { replaceUrl: true });
      }
    });
  }

  /** Downloads the Observables as CSV with the current search, filters and sort (one row per Query). */
  protected exportCsv(): Promise<void> {
    return downloadCsv(this.exporting, () => this.api.exportCsv(this.filterParams()));
  }

  /** Runs a search (button or Enter); an empty query clears it and lists every type again. */
  protected search({ scope, query }: SearchBarResult): void {
    this.state.set({
      q: query,
      type: query
        ? (OBSERVABLE_TYPES.find((t) => t === scope) ?? DEFAULT_SEARCH_TYPE)
        : DEFAULT_SEARCH_TYPE,
    });
  }

  protected applyFilters({ values }: FilterDialogResult): void {
    const fp = values['fp']?.[0];
    this.state.set({
      connector: values['connector'] ?? [],
      found: values['found'] ?? [],
      seen: values['seen'] ?? [],
      label: values['label'] ?? [],
      asset: values['asset'] ?? [],
      fp: fp === 'include' || fp === 'only' ? fp : 'hide',
    });
  }

  protected clearFilters(): void {
    this.state.set({
      q: '',
      type: DEFAULT_SEARCH_TYPE,
      connector: [],
      found: [],
      seen: [],
      label: [],
      asset: [],
      fp: 'hide',
    });
  }

  protected setSorting(sorting: SortingState): void {
    this.state.set({ sort: fromSorting(sorting, SORT_FIELDS, DEFAULT_SORT) });
  }

  protected setPage(index: number): void {
    this.state.set({ page: index + 1 });
  }
}
