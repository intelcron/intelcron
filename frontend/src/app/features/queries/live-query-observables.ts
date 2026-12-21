import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideBan, lucideCrosshair, lucideUndo2 } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import type { SortingState } from '@tanstack/angular-table';
import { ExportButton, FilterDialog, type FilterDialogResult, type FilterField } from 'ui';
import { assetFilterField, assetParam } from '../observables/asset-filter';
import { downloadCsv } from '../../data-access/csv-file';
import type { ApiError } from '../../data-access/api-error';
import { AuthService } from '../../data-access/auth';
import {
  type FalsePositiveMark as ApiMark,
  QueryObservablesApi,
} from '../../data-access/query-observables-api';
import {
  FP_FILTER_LABELS,
  type FalsePositiveMark,
  type FpFilter,
} from '../../mock/false-positives';
import { observableKey } from '../../mock/org-observables';
import { type FalsePositiveInput, FalsePositiveDialog } from './false-positive-dialog';
import {
  OBSERVABLE_TYPE_LABELS,
  type ObservableType,
  type MockObservable,
} from '../../mock/query-detail';
import { typeList } from '../../mock/tracked-types';
import { NextRunText } from './next-run-text';
import { QueryContext } from './query-context';
import { QueryEmptyState } from './query-empty-state';
import { QUERY_OBSERVABLES_PAGE_SIZE, QueryObservablesTable } from './query-observables-table';
import {
  DEFAULT_QUERY_OBSERVABLE_SORT,
  fpFromDialog,
  injectQueryObservablesState,
  QUERY_OBSERVABLE_SORT_FIELDS,
} from './query-observables-state';
import { formatSort, fromSorting, toSorting } from '../../routing/url-state';
import {
  ObservableDetailsSheet,
  type ObservableRef,
} from '../observables/observable-details-sheet';

/**
 * Observables tab of a real Query: its unique Observables from the API, paged and sorted by the server. Quick filter
 * "tracked only" (default) / "all" and a Filters dialog (search, Type, Last seen); everything in the URL
 * (`show`, `q`, `type`, `seen`, `sort`, `page`), like the prototype. False positives come later.
 */
@Component({
  selector: 'app-live-query-observables',
  imports: [
    HlmButtonImports,
    HlmCardImports,
    HlmToggleGroupImports,
    ExportButton,
    FilterDialog,
    QueryObservablesTable,
    ObservableDetailsSheet,
    NgIcon,
    FalsePositiveDialog,
    QueryEmptyState,
    NextRunText,
  ],
  providers: [provideIcons({ lucideBan, lucideCrosshair, lucideUndo2 })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section hlmCard aria-labelledby="observables-title">
      <div hlmCardHeader class="flex flex-row flex-wrap items-start justify-between gap-4">
        <div class="space-y-1.5">
          <h3 hlmCardTitle id="observables-title">Extracted Observables</h3>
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
                (click)="setFp('include')"
              >
                Show
              </button>
            }
          </p>
        </div>
        @if (hasObservables()) {
          <div class="flex flex-wrap items-center gap-2">
            <ui-export-button
              hint="The listed Observables with the current filters and sort, with this Query's details (at most 100,000 rows)"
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
        }
      </div>

      <div hlmCardContent class="space-y-4">
        @if (!ctx.lastComplete() && !hasObservables()) {
          <app-query-empty-state icon="lucideCrosshair" title="No Observables yet">
            Observables (IPs, domains, URLs, hashes, ASNs and open ports) are extracted from every
            complete Run and listed here.
            <app-next-run-text [query]="query()" />
          </app-query-empty-state>
        } @else if (observables.error()) {
          <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
            <p>The Observables could not be loaded.</p>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="observables.reload()">
              Try again
            </button>
          </div>
        } @else {
          <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
            <hlm-toggle-group
              type="single"
              variant="outline"
              size="sm"
              aria-label="Which Observables to show"
              aria-describedby="observables-tracked-hint"
              [value]="trackedOnly() ? 'tracked' : 'all'"
              (valueChange)="setShow($event)"
            >
              <button hlmToggleGroupItem value="tracked">Show tracked only</button>
              <button hlmToggleGroupItem value="all">Show all Observables</button>
            </hlm-toggle-group>
            <span id="observables-tracked-hint" class="text-muted-foreground text-xs"
              >Tracked: {{ trackedText() }}</span
            >
          </div>

          @if (actionError(); as message) {
            <p role="alert" class="text-destructive text-sm">{{ message }}</p>
          }
          @if (selected().length) {
            <div
              class="bg-muted flex flex-wrap items-center gap-2 rounded-md px-3 py-2 text-sm"
              role="region"
              aria-label="Selected Observables"
            >
              <span class="me-auto font-medium" aria-live="polite"
                >{{ selected().length }} selected</span
              >
              <button
                hlmBtn
                size="sm"
                type="button"
                [disabled]="busy()"
                (click)="fpDialog().open(selected().length)"
              >
                <ng-icon name="lucideBan" aria-hidden="true" />Mark as false positive
              </button>
              @if (selectedMarked().length) {
                <button
                  hlmBtn
                  variant="outline"
                  size="sm"
                  type="button"
                  [disabled]="busy()"
                  (click)="unmark()"
                >
                  <ng-icon name="lucideUndo2" aria-hidden="true" />Unmark
                  {{ selectedMarked().length }}
                </button>
              }
              <button hlmBtn variant="ghost" size="sm" type="button" (click)="selected.set([])">
                Clear selection
              </button>
            </div>
          }
          @if (page(); as p) {
            <app-query-observables-table
              [rows]="rows()"
              [total]="p.total"
              [sorting]="sorting()"
              [pageIndex]="pageIndex()"
              [trackedTypes]="tracked()"
              [markTracked]="!trackedOnly()"
              [selectable]="canMark()"
              [(selected)]="selected"
              [fpMark]="markOf"
              [openable]="true"
              [selectedKey]="openKey()"
              (sortingChange)="setSorting($event)"
              (pageIndexChange)="setPage($event)"
              (open)="opened.set({ type: $event.type, value: $event.value })"
            >
              <span empty>
                No Observables match these filters.
                @if (filtered()) {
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
                }
              </span>
            </app-query-observables-table>
          } @else {
            <p class="text-muted-foreground text-sm" aria-live="polite">Loading Observables…</p>
          }
        }
      </div>
    </section>
    <app-false-positive-dialog (confirmed)="mark($event)" />
    <app-observable-details-sheet [observable]="opened()" (closed)="opened.set(null)" />
  `,
})
export class LiveQueryObservables {
  /** The tab's search, filters, sort and page, kept in the URL (see injectQueryObservablesState). */
  protected readonly state = injectQueryObservablesState();

  protected readonly ctx = inject(QueryContext);
  private readonly api = inject(QueryObservablesApi);

  protected readonly query = computed(() =>
    this.ctx.query.hasValue() ? this.ctx.query.value() : undefined,
  );
  protected readonly tracked = computed<ObservableType[]>(() => this.query()?.trackedTypes ?? []);
  protected readonly trackedText = computed(() => typeList(this.tracked(), OBSERVABLE_TYPE_LABELS));
  protected readonly trackedOnly = computed(() => this.state.show() !== 'all');
  /** 0-based page index from the 1-based `page` param. */
  protected readonly pageIndex = computed(() => this.state.page() - 1);

  /** The filters and sort from the URL, as the list and the export take them (undefined without a Query). */
  private readonly filterParams = computed(() => {
    const id = this.query()?.id;
    return id
      ? {
          queryId: id,
          show: this.trackedOnly() ? ('tracked' as const) : ('all' as const),
          type: this.state.type().join(',') || undefined,
          lastSeen: this.state.seen().join(',') || undefined,
          q: this.state.q() || undefined,
          sort:
            formatSort(this.state.sort()) === formatSort(DEFAULT_QUERY_OBSERVABLE_SORT)
              ? undefined
              : formatSort(this.state.sort()),
          fp: this.fpFilter() === 'hide' ? undefined : this.fpFilter(),
          asset: assetParam(this.state.asset()),
        }
      : undefined;
  });
  protected readonly exporting = signal(false);
  /** The Observable shown in the side panel, as on the Observables overview. */
  protected readonly opened = signal<ObservableRef | null>(null);
  protected readonly openKey = computed(() => {
    const o = this.opened();
    return o ? observableKey(o.type, o.value) : null;
  });

  protected readonly observables = rxResource({
    params: () => {
      this.ctx.dataVersion(); // reload when a Run ends
      const filters = this.filterParams();
      return filters
        ? { ...filters, page: this.pageIndex() + 1, pageSize: QUERY_OBSERVABLES_PAGE_SIZE }
        : undefined;
    },
    stream: ({ params }) => this.api.list(params),
  });
  protected readonly page = computed(() =>
    this.observables.hasValue() ? this.observables.value() : undefined,
  );

  /** Observables within the tracked/all choice, before the dialog's filters (from the facets). */
  private readonly shownTotal = computed(() =>
    (this.page()?.facets.types ?? []).reduce((n, f) => n + f.count, 0),
  );
  protected readonly hasObservables = computed(() => this.shownTotal() > 0 || !!this.page()?.total);
  protected readonly filtered = computed(
    () =>
      !!(
        this.state.q().trim() ||
        this.state.type().length ||
        this.state.seen().length ||
        this.state.asset().length ||
        this.fpFilter() !== 'hide'
      ),
  );
  protected readonly fpFilter = this.state.fp;
  /** False positives left out by the default "Hide". */
  protected readonly hiddenFp = computed(() =>
    this.fpFilter() === 'hide' ? (this.page()?.falsePositives ?? 0) : 0,
  );

  private readonly auth = inject(AuthService);
  /** The Query's author and Admins mark its Observables (ADR-0010). */
  protected readonly canMark = computed(() => {
    const me = this.auth.user();
    return (
      !!me && (me.role === 'admin' || (me.role === 'analyst' && this.query()?.author.id === me.id))
    );
  });
  protected readonly selected = signal<readonly string[]>([]);
  protected readonly busy = signal(false);
  protected readonly actionError = signal('');
  protected readonly fpDialog = viewChild.required(FalsePositiveDialog);

  /** The marks on the current page, by Observable key, in the table's shape. */
  private readonly marks = computed(() => {
    const out = new Map<string, FalsePositiveMark>();
    for (const i of this.page()?.items ?? []) {
      if (i.falsePositive) {
        out.set(
          observableKey(i.type, i.value),
          toTableMark(observableKey(i.type, i.value), i.falsePositive),
        );
      }
    }
    return out;
  });
  /** Stable function for the table: the mark that applies to a row. */
  protected readonly markOf = (observable: MockObservable) =>
    this.marks().get(observableKey(observable.type, observable.value));
  private readonly selectedObservables = computed(() => {
    const keys = new Set(this.selected());
    return (this.page()?.items ?? [])
      .filter((i) => keys.has(observableKey(i.type, i.value)))
      .map((i) => ({ type: i.type, value: i.value }));
  });
  protected readonly selectedMarked = computed(() =>
    this.selectedObservables().filter((i) => this.marks().has(observableKey(i.type, i.value))),
  );

  protected async mark(input: FalsePositiveInput): Promise<void> {
    const observables = this.selectedObservables();
    await this.save(() =>
      this.api.mark(this.query()?.id ?? '', {
        observables,
        reason: input.reason,
        note: input.note.trim() || undefined,
        scope: input.orgWide ? 'org' : 'query',
      }),
    );
  }

  protected async unmark(): Promise<void> {
    const observables = this.selectedMarked();
    await this.save(() => this.api.unmark(this.query()?.id ?? '', observables));
  }

  /** Saves, then reloads the Observables, the Runs (their New Observables) and the Overview's numbers. */
  private async save(request: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.actionError.set('');
    try {
      await request();
      this.selected.set([]);
    } catch (e) {
      this.actionError.set((e as ApiError).message);
    } finally {
      this.busy.set(false);
      this.observables.reload();
      this.ctx.runList.reload();
      this.ctx.dataVersion.update((v) => v + 1);
    }
  }

  protected setFp(value: FpFilter): void {
    this.state.set({ fp: value });
  }

  protected readonly summary = computed(() => {
    const p = this.page();
    if (!p) {
      return 'Every unique Observable this Query found, with first and last seen.';
    }
    const runs = `from ${this.ctx.runTotal()} ${this.ctx.runTotal() === 1 ? 'Run' : 'Runs'}`;
    return this.filtered()
      ? `${p.total} of ${this.shownTotal()} Observables ${runs}`
      : `${this.shownTotal()} Observables ${runs}`;
  });

  protected readonly rows = computed<MockObservable[]>(() =>
    (this.page()?.items ?? []).map((i) => ({
      value: i.value,
      type: i.type,
      firstSeen: new Date(i.firstSeen),
      lastSeen: new Date(i.lastSeen),
      timesSeen: i.timesSeen,
      matchesAsset: i.matchesAsset,
    })),
  );

  protected readonly filterFields = computed<FilterField[]>(() => {
    const facets = this.page()?.facets;
    return [
      {
        key: 'type',
        label: 'Type',
        options: (facets?.types ?? []).map((f) => ({
          value: f.value,
          label: f.label,
          count: f.count,
        })),
      },
      {
        key: 'seen',
        label: 'Last seen',
        options: (facets?.lastSeen ?? []).map((f) => ({
          value: f.value,
          label: f.label,
          count: f.count,
        })),
      },
      {
        key: 'fp',
        label: 'False positives',
        single: { defaultValue: 'hide' },
        options: (Object.keys(FP_FILTER_LABELS) as FpFilter[]).map((f) => ({
          value: f,
          label: FP_FILTER_LABELS[f],
          count: f === 'only' ? (this.page()?.falsePositives ?? 0) : undefined,
        })),
      },
      assetFilterField(this.page()?.assetMatches),
    ];
  });

  protected readonly filterValues = computed(() => ({
    type: [...this.state.type()],
    seen: [...this.state.seen()],
    asset: [...this.state.asset()],
    fp: this.fpFilter() === 'hide' ? [] : [this.fpFilter()],
  }));

  protected readonly sorting = computed<SortingState>(() => toSorting(this.state.sort()));

  constructor() {
    // An empty page past the last one (an old link, or fewer Observables now) shows the last page instead.
    effect(() => {
      const p = this.page();
      const last = Math.max(1, Math.ceil((p?.total ?? 0) / QUERY_OBSERVABLES_PAGE_SIZE));
      if (p && !p.items.length && this.state.page() > last) {
        this.state.set({ page: last }, { replaceUrl: true });
      }
    });
  }

  protected setShow(value: unknown): void {
    if (value === 'tracked' || value === 'all') {
      this.state.set({ show: value });
    }
  }

  /** Downloads the Observables as CSV with the current filters and sort. */
  protected exportCsv(): Promise<void> {
    const filters = this.filterParams();
    return filters
      ? downloadCsv(this.exporting, () => this.api.exportCsv(filters))
      : Promise.resolve();
  }

  protected applyFilters({ values, search }: FilterDialogResult): void {
    this.state.set({
      q: search,
      type: values['type'] ?? [],
      seen: values['seen'] ?? [],
      asset: values['asset'] ?? [],
      fp: fpFromDialog(values['fp']),
    });
  }

  protected clearFilters(): void {
    this.state.set({ q: '', type: [], seen: [], asset: [], fp: 'hide' });
  }

  protected setSorting(sorting: SortingState): void {
    this.state.set({
      sort: fromSorting(sorting, QUERY_OBSERVABLE_SORT_FIELDS, DEFAULT_QUERY_OBSERVABLE_SORT),
    });
  }

  protected setPage(index: number): void {
    this.state.set({ page: index + 1 });
  }
}

/** A mark from the API in the table's shape (it shows the reason, scope, who and when). */
function toTableMark(key: string, m: ApiMark): FalsePositiveMark {
  return {
    key,
    scope: m.scope,
    queryId: m.queryId,
    reason: m.reason,
    note: m.note,
    by: m.by.displayName,
    at: new Date(m.at),
  };
}
