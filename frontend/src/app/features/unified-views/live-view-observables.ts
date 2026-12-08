import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { rxResource, toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';
import type { SortingState } from '@tanstack/angular-table';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import { ExportButton, FilterDialog, type FilterDialogResult, type FilterField } from 'ui';
import { downloadCsv } from '../../data-access/csv-file';
import type { FacetValue } from '../../api/generated/models/facet-value';
import { UnifiedViewsApi, type ViewObservableList } from '../../data-access/unified-views-api';
import { FP_FILTER_LABELS, type FpFilter } from '../../mock/false-positives';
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

const DEFAULT_SORT = 'lastSeen.desc';
const FILTER_KEYS = ['type', 'connector', 'found', 'fp'] as const;
const list = (param: string | null | undefined): string[] =>
  param ? param.split(',').filter(Boolean) : [];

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
                (click)="updateParams({ fp: 'include', page: null })"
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
            [search]="param('q')"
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
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly api = inject(UnifiedViewsApi);
  private readonly ctx = inject(UnifiedViewContext);

  private readonly params = toSignal(this.route.queryParamMap, {
    initialValue: this.route.snapshot.queryParamMap,
  });
  protected param(key: string): string {
    return this.params().get(key) ?? '';
  }

  /** The Observable shown in the side panel, as on the Observables overview. */
  protected readonly opened = signal<ViewObservableRow | null>(null);
  protected readonly trackedOnly = computed(() => this.param('show') !== 'all');
  protected readonly fpFilter = computed<FpFilter>(() => {
    const fp = this.param('fp');
    return fp === 'include' || fp === 'only' ? fp : 'hide';
  });
  protected readonly pageIndex = computed(() => Math.max(1, Number(this.param('page')) || 1) - 1);
  protected readonly sorting = computed<SortingState>(() => {
    const [id, dir] = (this.param('sort') || DEFAULT_SORT).split('.');
    return [{ id, desc: dir !== 'asc' }];
  });

  /** The members' Tracked Observable types together. */
  protected readonly trackedText = computed(() => {
    const types = new Set((this.ctx.value()?.members ?? []).flatMap((m) => m.trackedTypes));
    return typeList([...types] as ObservableType[], OBSERVABLE_TYPE_LABELS) || 'none';
  });

  /** The filters and sort from the URL, as the list and the export take them. */
  private readonly filterParams = computed(() => ({
    viewId: this.ctx.viewId(),
    show: this.trackedOnly() ? ('tracked' as const) : ('all' as const),
    type: this.param('type') || undefined,
    connector: this.param('connector') || undefined,
    found: this.param('found') || undefined,
    fp: this.fpFilter() === 'hide' ? undefined : this.fpFilter(),
    q: this.param('q').trim() || undefined,
    sort: this.param('sort') || undefined,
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
      };
    }),
  );

  protected readonly hasFilters = computed(
    () => !!this.param('q').trim() || FILTER_KEYS.some((k) => !!this.param(k)),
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
  protected readonly filterValues = computed(() =>
    Object.fromEntries(FILTER_KEYS.map((k) => [k, list(this.param(k))])),
  );

  /** Downloads the Observables as CSV with the current filters and sort (one row per member Query). */
  protected exportCsv(): Promise<void> {
    return downloadCsv(this.exporting, () => this.api.exportCsv(this.filterParams()));
  }

  protected applyFilters({ values, search }: FilterDialogResult): void {
    const param = (key: string) => (values[key]?.length ? values[key].join(',') : null);
    this.updateParams({
      q: search || null,
      ...Object.fromEntries(FILTER_KEYS.map((k) => [k, param(k)])),
      page: null,
    });
  }

  protected clearFilters(): void {
    this.updateParams({
      q: null,
      ...Object.fromEntries(FILTER_KEYS.map((k) => [k, null])),
      page: null,
    });
  }

  protected setShow(value: unknown): void {
    if (value === 'tracked' || value === 'all') {
      this.updateParams({ show: value === 'all' ? 'all' : null, page: null });
    }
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
