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
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import { ExportButton, FilterDialog, type FilterDialogResult, type FilterField } from 'ui';
import { downloadCsv } from '../../data-access/csv-file';
import type { FacetValue } from '../../api/generated/models/facet-value';
import { UnifiedViewsApi, type ViewObservableList } from '../../data-access/unified-views-api';
import { FP_FILTER_LABELS, type FpFilter } from '../../mock/false-positives';
import { assetFilterField, assetParam } from '../observables/asset-filter';
import { OBSERVABLE_TYPE_LABELS, type ObservableType } from '../../mock/query-detail';
import { CONNECTOR_LABELS, type ConnectorId } from '../../mock/query-tree';
import { typeList } from '../../mock/tracked-types';
import { UnifiedViewContext } from './unified-view-context';
import {
  VIEW_OBSERVABLES_PAGE_SIZE,
  type ViewObservableRow,
  ViewObservablesTable,
} from './view-observables-table';
import { ObservableDetailsSheet } from '../observables/observable-details-sheet';
import { fpFromDialog } from '../queries/query-observables-state';
import { formatSort, fromSorting, toSorting } from '../../routing/url-state';
import {
  DEFAULT_VIEW_OBSERVABLE_SORT,
  injectViewObservablesState,
  VIEW_OBSERVABLE_SORT_FIELDS,
} from './view-observables-state';

const LIST_FILTER_KEYS = ['type', 'connector', 'found', 'asset'] as const;

/**
 * The Observables tab of a real Unified view (U2): its distinct Observables from the API with Found by and First found by, the
 * members' Tracked Observable types by default ("Show all types" as on a Query), a Filters dialog (search, Type,
 * Connector, Found by, False positives) and server sorting and paging, all in the URL. False positives (marked for
 * the Organization or by every member that found them) are hidden by default.
 */
@Component({
  selector: 'app-live-view-observables',
  imports: [
    HlmButtonImports,
    HlmCardImports,
    HlmToggleGroupImports,
    ExportButton,
    ObservableDetailsSheet,
    FilterDialog,
    ViewObservablesTable,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block' },
  template: `
    <section hlmCard aria-labelledby="view-observables-title">
      <div hlmCardHeader class="flex flex-row flex-wrap items-start justify-between gap-4">
        <div class="space-y-1.5">
          <h3 hlmCardTitle id="view-observables-title">Distinct Observables</h3>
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
          <hlm-toggle-group
            type="single"
            variant="outline"
            size="sm"
            aria-label="Which Observables to show"
            aria-describedby="view-observables-tracked-hint"
            [value]="trackedOnly() ? 'tracked' : 'all'"
            (valueChange)="setShow($event)"
          >
            <button hlmToggleGroupItem value="tracked">Show tracked only</button>
            <button hlmToggleGroupItem value="all">Show all types</button>
          </hlm-toggle-group>
          <span id="view-observables-tracked-hint" class="text-muted-foreground text-xs"
            >Tracked: {{ trackedText() }}</span
          >
          <ui-export-button
            hint="One row per member Query that found each Observable, with the current filters and sort (at most 100,000 rows)"
            [busy]="exporting()"
            [disabled]="!page()?.total"
            (export)="exportCsv()"
          />
          <ui-filter-dialog
            title="Filter Observables"
            searchPlaceholder="IP, domain, URL, hash…"
            [searchEnabled]="true"
            [fields]="filterFields()"
            [values]="filterValues()"
            [search]="state.q()"
            (applied)="applyFilters($event)"
          />
        </div>
      </div>
      <div hlmCardContent>
        @if (observables.error()) {
          <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
            <p>The Observables could not be loaded.</p>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="observables.reload()">
              Try again
            </button>
          </div>
        } @else if (page(); as p) {
          <app-view-observables-table
            [rows]="rows()"
            [total]="p.total"
            [sorting]="sorting()"
            [pageIndex]="pageIndex()"
            [selectedKey]="opened()?.key ?? null"
            (sortingChange)="setSorting($event)"
            (pageIndexChange)="setPage($event)"
            (open)="opened.set($event)"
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
                No Observables yet. They appear once the view's Queries have complete Runs.
              }
            </span>
          </app-view-observables-table>
        } @else {
          <p class="text-muted-foreground text-sm" aria-live="polite">Loading Observables…</p>
        }
      </div>
    </section>

    <app-observable-details-sheet [observable]="opened()" (closed)="opened.set(null)" />
  `,
})
export class LiveViewObservables {
  private readonly api = inject(UnifiedViewsApi);
  private readonly ctx = inject(UnifiedViewContext);

  /** The tab's search, filters, sort and page, kept in the URL (see injectViewObservablesState). */
  protected readonly state = injectViewObservablesState();

  /** The Observable shown in the side panel, as on the Observables overview. */
  protected readonly opened = signal<ViewObservableRow | null>(null);
  protected readonly trackedOnly = computed(() => this.state.show() !== 'all');
  protected readonly fpFilter = this.state.fp;
  protected readonly pageIndex = computed(() => this.state.page() - 1);
  protected readonly sorting = computed<SortingState>(() => toSorting(this.state.sort()));

  /** The members' Tracked Observable types together. */
  protected readonly trackedText = computed(() => {
    const types = new Set((this.ctx.value()?.members ?? []).flatMap((m) => m.trackedTypes));
    return typeList([...types] as ObservableType[], OBSERVABLE_TYPE_LABELS) || 'none';
  });

  /** The filters and sort from the URL, as the list and the export take them. */
  private readonly filterParams = computed(() => ({
    viewId: this.ctx.viewId(),
    show: this.trackedOnly() ? ('tracked' as const) : ('all' as const),
    type: this.state.type().join(',') || undefined,
    connector: this.state.connector().join(',') || undefined,
    found: this.state.found().join(',') || undefined,
    fp: this.fpFilter() === 'hide' ? undefined : this.fpFilter(),
    asset: assetParam(this.state.asset()),
    q: this.state.q().trim() || undefined,
    sort:
      formatSort(this.state.sort()) === formatSort(DEFAULT_VIEW_OBSERVABLE_SORT)
        ? undefined
        : formatSort(this.state.sort()),
  }));
  protected readonly exporting = signal(false);

  protected readonly observables = rxResource({
    params: () => ({
      ...this.filterParams(),
      version: this.ctx.etag(),
      page: this.pageIndex() + 1,
      pageSize: VIEW_OBSERVABLES_PAGE_SIZE,
    }),
    // `version` reloads the list after a member is added or removed.
    stream: ({ params }) => {
      const { version, ...query } = params;
      void version;
      return this.api.observables(query);
    },
  });
  protected readonly page = computed<ViewObservableList | undefined>(() =>
    this.observables.hasValue() ? this.observables.value() : undefined,
  );

  protected readonly rows = computed<ViewObservableRow[]>(() =>
    (this.page()?.items ?? []).map((i) => {
      const ref = (q: { id: string; name: string; connector: ConnectorId }) => ({
        id: q.id,
        name: q.name,
        connectorLabel: CONNECTOR_LABELS[q.connector],
      });
      return {
        key: `${i.type}:${i.value}`,
        type: i.type,
        value: i.value,
        foundBy: i.foundBy.map(ref),
        firstFoundBy: ref(i.firstFoundBy),
        firstSeen: new Date(i.firstSeen),
        lastSeen: new Date(i.lastSeen),
        falsePositive: i.falsePositive,
        matchesAsset: i.matchesAsset,
      };
    }),
  );

  protected readonly hasFilters = computed(
    () =>
      !!this.state.q().trim() ||
      this.fpFilter() !== 'hide' ||
      LIST_FILTER_KEYS.some((k) => this.state[k]().length > 0),
  );
  /** Observables within the tracked/all choice (the type facets count each once). */
  private readonly shownCount = computed(() =>
    (this.page()?.facets.types ?? []).reduce((n, f) => n + f.count, 0),
  );
  protected readonly summary = computed(() => {
    const p = this.page();
    if (!p) {
      return 'Every distinct Observable its Queries found, with who found it first.';
    }
    const all = this.shownCount().toLocaleString('en');
    return this.hasFilters()
      ? `${p.total.toLocaleString('en')} of ${all} Observables`
      : `${all} Observables`;
  });
  protected readonly hiddenFp = computed(() =>
    this.fpFilter() === 'hide' ? (this.page()?.falsePositives ?? 0) : 0,
  );

  protected readonly filterFields = computed<FilterField[]>(() => {
    const f = this.page()?.facets;
    const options = (values: readonly FacetValue[] | undefined) =>
      (values ?? []).map((v) => ({ value: v.value, label: v.label, count: v.count }));
    return [
      { key: 'type', label: 'Type', options: options(f?.types) },
      { key: 'connector', label: 'Connector', options: options(f?.connectors) },
      { key: 'found', label: 'Found by', options: options(f?.found) },
      assetFilterField(this.page()?.assetMatches),
      {
        key: 'fp',
        label: 'False positives',
        single: { defaultValue: 'hide' },
        options: (Object.keys(FP_FILTER_LABELS) as FpFilter[]).map((v) => ({
          value: v,
          label: FP_FILTER_LABELS[v],
          count: v === 'only' ? (this.page()?.falsePositives ?? 0) : undefined,
        })),
      },
    ];
  });
  protected readonly filterValues = computed(() => ({
    ...Object.fromEntries(LIST_FILTER_KEYS.map((k) => [k, [...this.state[k]()]])),
    fp: this.fpFilter() === 'hide' ? [] : [this.fpFilter()],
  }));

  constructor() {
    // An empty page past the last one (an old link, or fewer Observables now) shows the last page instead.
    effect(() => {
      const p = this.page();
      const last = Math.max(1, Math.ceil((p?.total ?? 0) / VIEW_OBSERVABLES_PAGE_SIZE));
      if (p && !p.items.length && this.state.page() > last) {
        this.state.set({ page: last }, { replaceUrl: true });
      }
    });
  }

  /** Downloads the Observables as CSV with the current filters and sort (one row per member Query). */
  protected exportCsv(): Promise<void> {
    return downloadCsv(this.exporting, () => this.api.exportCsv(this.filterParams()));
  }

  protected applyFilters({ values, search }: FilterDialogResult): void {
    this.state.set({
      q: search,
      type: values['type'] ?? [],
      connector: values['connector'] ?? [],
      found: values['found'] ?? [],
      asset: values['asset'] ?? [],
      fp: fpFromDialog(values['fp']),
    });
  }

  protected clearFilters(): void {
    this.state.set({ q: '', type: [], connector: [], found: [], asset: [], fp: 'hide' });
  }

  protected setShow(value: unknown): void {
    if (value === 'tracked' || value === 'all') {
      this.state.set({ show: value });
    }
  }

  protected setSorting(sorting: SortingState): void {
    this.state.set({
      sort: fromSorting(sorting, VIEW_OBSERVABLE_SORT_FIELDS, DEFAULT_VIEW_OBSERVABLE_SORT),
    });
  }

  protected setPage(index: number): void {
    this.state.set({ page: index + 1 });
  }
}
