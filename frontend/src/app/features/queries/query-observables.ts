import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { LiveQueryObservables } from './live-query-observables';
import { QueryContext } from './query-context';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideBan, lucideDownload, lucideUndo2 } from '@ng-icons/lucide';
import type { SortingState } from '@tanstack/angular-table';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import { FilterDialog, type FilterDialogResult, type FilterField } from 'ui';
import {
  getMockQueryDetail,
  OBSERVABLE_TYPE_LABELS,
  type MockObservable,
} from '../../mock/query-detail';
import { ALL_OBSERVABLE_TYPES, trackedTypes, typeList } from '../../mock/tracked-types';
import {
  LAST_SEEN_LABELS,
  type LastSeenBucket,
  lastSeenBucket,
} from '../observables/observable-filters';
import { QUERY_OBSERVABLES_PAGE_SIZE, QueryObservablesTable } from './query-observables-table';
import {
  DEFAULT_QUERY_OBSERVABLE_SORT,
  fpFromDialog,
  injectQueryObservablesState,
  QUERY_OBSERVABLE_SORT_FIELDS,
} from './query-observables-state';
import { fromSorting, toSorting } from '../../routing/url-state';
import { FalsePositiveDialog, type FalsePositiveInput } from './false-positive-dialog';
import {
  applyFpFilter,
  falsePositiveMark,
  FP_FILTER_LABELS,
  type FpFilter,
  markFalsePositives,
  unmarkFalsePositives,
} from '../../mock/false-positives';
import { observableKey } from '../../mock/org-observables';

/**
 * Observables tab: the Observables this Query extracted. Quick filter "tracked only" (default) / "all", a Filters
 * dialog (search, Type, Last seen, False positives), sorting and paging — all kept in the URL. Select Observables
 * to mark or unmark them as false positives. Export is a prototype placeholder.
 */
@Component({
  selector: 'app-query-observables',
  imports: [
    LiveQueryObservables,
    NgIcon,
    HlmButtonImports,
    HlmCardImports,
    HlmToggleGroupImports,
    FilterDialog,
    QueryObservablesTable,
    FalsePositiveDialog,
  ],
  providers: [provideIcons({ lucideBan, lucideDownload, lucideUndo2 })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (detail(); as d) {
      <section hlmCard aria-labelledby="observables-title">
        <div hlmCardHeader class="flex flex-row flex-wrap items-start justify-between gap-4">
          <div class="space-y-1.5">
            <h3 hlmCardTitle id="observables-title">Extracted Observables</h3>
            <p hlmCardDescription aria-live="polite">
              @if (rows().length === d.observables.length) {
                {{ d.observables.length }} Observables from {{ d.runs.length }} Runs
              } @else {
                {{ rows().length }} of {{ d.observables.length }} Observables from
                {{ d.runs.length }} Runs
              }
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
          <div class="flex flex-wrap items-center gap-2">
            <ui-filter-dialog
              title="Filter Observables"
              searchPlaceholder="IP, domain, URL, hash…"
              [searchEnabled]="true"
              [fields]="filterFields()"
              [values]="filterValues()"
              [search]="state.q()"
              (applied)="applyFilters($event)"
            />
            <button
              hlmBtn
              variant="outline"
              size="sm"
              type="button"
              title="Export to CSV (not in the prototype yet)"
            >
              <ng-icon name="lucideDownload" aria-hidden="true" />Export
            </button>
          </div>
        </div>

        <div hlmCardContent class="space-y-4">
          <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
            <hlm-toggle-group
              type="single"
              variant="outline"
              size="sm"
              aria-label="Which Observables to show"
              [attr.aria-describedby]="'observables-tracked-hint'"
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

          @if (selected().length) {
            <div
              class="bg-muted flex flex-wrap items-center gap-2 rounded-md px-3 py-2 text-sm"
              role="region"
              aria-label="Selected Observables"
            >
              <span class="me-auto font-medium" aria-live="polite"
                >{{ selected().length }} selected</span
              >
              <button hlmBtn size="sm" type="button" (click)="fpDialog().open(selected().length)">
                <ng-icon name="lucideBan" aria-hidden="true" />Mark as false positive
              </button>
              @if (selectedFpCount()) {
                <button hlmBtn variant="outline" size="sm" type="button" (click)="unmark()">
                  <ng-icon name="lucideUndo2" aria-hidden="true" />Unmark {{ selectedFpCount() }}
                </button>
              }
              <button hlmBtn variant="ghost" size="sm" type="button" (click)="selected.set([])">
                Clear selection
              </button>
            </div>
          }

          <app-query-observables-table
            [(selected)]="selected"
            [fpMark]="markOf"
            [rows]="rows()"
            [sorting]="sorting()"
            [pageIndex]="pageIndex()"
            [trackedTypes]="tracked()"
            [markTracked]="!trackedOnly()"
            (sortingChange)="setSorting($event)"
            (pageIndexChange)="setPage($event)"
          >
            <span empty>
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
            </span>
          </app-query-observables-table>
        </div>
      </section>
      <app-false-positive-dialog (confirmed)="mark($event)" />
    } @else if (!ctx.isMock()) {
      <app-live-query-observables />
    }
  `,
})
export class QueryObservables {
  readonly queryId = input('');
  /** The tab's search, filters, sort and page, kept in the URL (shared with the live tab). */
  protected readonly state = injectQueryObservablesState();

  protected readonly ctx = inject(QueryContext);
  protected readonly detail = computed(() => getMockQueryDetail(this.queryId()));
  protected readonly tracked = computed(() => {
    const q = this.detail()?.query;
    return q ? trackedTypes(q) : [];
  });
  protected readonly trackedText = computed(() => typeList(this.tracked(), OBSERVABLE_TYPE_LABELS));
  protected readonly trackedOnly = computed(() => this.state.show() !== 'all');

  /** Observables after the quick filter: the set the Filters dialog works on. */
  private readonly base = computed<readonly MockObservable[]>(() => {
    const observables = this.detail()?.observables ?? [];
    return this.trackedOnly()
      ? observables.filter((i) => this.tracked().includes(i.type))
      : observables;
  });

  protected readonly fpFilter = this.state.fp;
  protected readonly selected = signal<readonly string[]>([]);
  protected readonly fpDialog = viewChild.required(FalsePositiveDialog);
  /** Stable function for the table: the mark that applies to an Observable in this Query (reactive). */
  protected readonly markOf = (observable: MockObservable) =>
    falsePositiveMark(this.queryId(), observable);

  /** After quick filter, Type, Last seen and search; before the false positive filter. */
  private readonly filtered = computed(() => {
    const types: readonly string[] = this.state.type();
    const seen: readonly string[] = this.state.seen();
    const search = this.state.q().trim().toLowerCase();
    return this.base().filter(
      (i) =>
        (!types.length || types.includes(i.type)) &&
        (!seen.length || seen.includes(lastSeenBucket(i))) &&
        (!search || i.value.toLowerCase().includes(search)),
    );
  });

  protected readonly rows = computed(() =>
    applyFpFilter(this.filtered(), this.fpFilter(), (i) => !!this.markOf(i)),
  );

  /** False positives left out by the default "Hide". */
  protected readonly hiddenFp = computed(() =>
    this.fpFilter() === 'hide' ? this.filtered().filter((i) => !!this.markOf(i)).length : 0,
  );

  private readonly selectedObservables = computed(() => {
    const keys = new Set(this.selected());
    return (this.detail()?.observables ?? []).filter((i) =>
      keys.has(observableKey(i.type, i.value)),
    );
  });
  protected readonly selectedFpCount = computed(
    () => this.selectedObservables().filter((i) => !!this.markOf(i)).length,
  );

  protected readonly filterFields = computed<FilterField[]>(() => {
    const base = this.base();
    const count = (match: (i: MockObservable) => boolean) => base.filter(match).length;
    return [
      {
        key: 'type',
        label: 'Type',
        options: ALL_OBSERVABLE_TYPES.filter((t) => base.some((i) => i.type === t)).map((t) => ({
          value: t,
          label: OBSERVABLE_TYPE_LABELS[t],
          count: count((i) => i.type === t),
        })),
      },
      {
        key: 'seen',
        label: 'Last seen',
        options: (Object.keys(LAST_SEEN_LABELS) as LastSeenBucket[]).map((b) => ({
          value: b,
          label: LAST_SEEN_LABELS[b],
          count: count((i) => lastSeenBucket(i) === b),
        })),
      },
      {
        key: 'fp',
        label: 'False positives',
        single: { defaultValue: 'hide' },
        options: (Object.keys(FP_FILTER_LABELS) as FpFilter[]).map((f) => ({
          value: f,
          label: FP_FILTER_LABELS[f],
          count: f === 'only' ? count((i) => !!this.markOf(i)) : undefined,
        })),
      },
    ];
  });

  protected readonly filterValues = computed(() => ({
    type: [...this.state.type()],
    seen: [...this.state.seen()],
    fp: this.fpFilter() === 'hide' ? [] : [this.fpFilter()],
  }));

  protected readonly sorting = computed<SortingState>(() => toSorting(this.state.sort()));

  /** 0-based page index, clamped to the available pages. */
  protected readonly pageIndex = computed(() => {
    const pages = Math.max(1, Math.ceil(this.rows().length / QUERY_OBSERVABLES_PAGE_SIZE));
    return Math.min(this.state.page(), pages) - 1;
  });

  protected setShow(value: unknown): void {
    if (value === 'tracked' || value === 'all') {
      this.state.set({ show: value });
    }
  }

  protected applyFilters({ values, search }: FilterDialogResult): void {
    this.state.set({
      q: search,
      type: values['type'] ?? [],
      seen: values['seen'] ?? [],
      fp: fpFromDialog(values['fp']),
    });
  }

  protected clearFilters(): void {
    this.state.set({ q: '', type: [], seen: [], fp: 'hide' });
  }

  protected setFp(value: FpFilter): void {
    this.state.set({ fp: value });
  }

  protected mark(input: FalsePositiveInput): void {
    markFalsePositives(this.queryId(), this.selectedObservables(), input);
    this.selected.set([]);
  }

  protected unmark(): void {
    unmarkFalsePositives(this.queryId(), this.selectedObservables());
    this.selected.set([]);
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
