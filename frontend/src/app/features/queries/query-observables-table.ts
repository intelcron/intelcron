import { DatePipe, DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, model, output } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideArrowDown,
  lucideArrowUp,
  lucideArrowUpDown,
  lucideChevronLeft,
  lucideChevronRight,
} from '@ng-icons/lucide';
import {
  createColumnHelper,
  createPaginatedRowModel,
  createSortedRowModel,
  injectTable,
  rowPaginationFeature,
  rowSortingFeature,
  sortFn_alphanumeric,
  sortFn_basic,
  type SortingState,
  tableFeatures,
} from '@tanstack/angular-table';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCheckboxImports } from '@spartan-ng/helm/checkbox';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { HlmTooltipImports } from '@spartan-ng/helm/tooltip';
import { FP_REASON_LABELS, type FalsePositiveMark } from '../../mock/false-positives';
import { observableKey } from '../../mock/org-observables';
import {
  OBSERVABLE_TYPE_LABELS,
  type ObservableType,
  type MockObservable,
} from '../../mock/query-detail';

/** Smaller than the Observables overview (50): a single Query usually has tens of Observables, not thousands. */
export const QUERY_OBSERVABLES_PAGE_SIZE = 25;

const features = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
  sortedRowModel: createSortedRowModel(),
  paginatedRowModel: createPaginatedRowModel(),
  sortFns: { alphanumeric: sortFn_alphanumeric, basic: sortFn_basic },
});

const column = createColumnHelper<typeof features, MockObservable>();

const columns = column.columns([
  column.accessor('value', { id: 'observable', header: 'Observable', sortFn: 'alphanumeric' }),
  column.accessor((r) => OBSERVABLE_TYPE_LABELS[r.type], {
    id: 'type',
    header: 'Type',
    sortFn: 'alphanumeric',
  }),
  column.accessor((r) => r.firstSeen.getTime(), {
    id: 'firstSeen',
    header: 'First seen',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
  column.accessor((r) => r.lastSeen.getTime(), {
    id: 'lastSeen',
    header: 'Last seen',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
  column.accessor('timesSeen', {
    id: 'timesSeen',
    header: 'Times seen',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
]);

const HEADERS: Record<string, string> = {
  observable: 'Observable',
  type: 'Type',
  firstSeen: 'First seen',
  lastSeen: 'Last seen',
  timesSeen: 'Times seen',
};

/**
 * Observables of one Query (TanStack Table v9: sorting + paging, Spartan helm table), same look as the Observables
 * overview. Presentational: sorting and page index are controlled by the parent (kept in the URL).
 * With `total`, `rows` is already the sorted page from the server (manual sorting and paging).
 * With `markTracked`, tracked types get a filled badge and a "tracked" note. A checkbox column selects
 * Observables (two-way `selected`); false positives are muted, struck through and badged with their reason.
 * With `openable`, a click on a row (or the Observable button, for keyboard users) emits `open`, as on the overview.
 */
@Component({
  selector: 'app-query-observables-table',
  imports: [
    DatePipe,
    DecimalPipe,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCheckboxImports,
    HlmTableImports,
    HlmTooltipImports,
  ],
  providers: [
    provideIcons({
      lucideArrowDown,
      lucideArrowUp,
      lucideArrowUpDown,
      lucideChevronLeft,
      lucideChevronRight,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div hlmTableContainer>
      <table hlmTable>
        <caption class="sr-only">
          Extracted Observables
        </caption>
        <thead hlmTHead>
          @for (group of table.getHeaderGroups(); track group.id) {
            <tr hlmTr>
              @if (selectable()) {
                <th hlmTh scope="col" class="w-10">
                  <hlm-checkbox
                    aria-label="Select all Observables on this page"
                    [checked]="allOnPageSelected()"
                    [indeterminate]="someOnPageSelected()"
                    [disabled]="!pageRows().length"
                    (checkedChange)="selectPage($event)"
                  />
                </th>
              }
              @for (header of group.headers; track header.id) {
                <th
                  hlmTh
                  scope="col"
                  [class.text-right]="header.column.id === 'timesSeen'"
                  [attr.aria-sort]="ariaSort(header.column.getIsSorted())"
                >
                  <button
                    type="button"
                    class="hover:text-foreground -mx-1 inline-flex items-center gap-1 rounded px-1 focus-visible:outline-2"
                    (click)="header.column.toggleSorting()"
                  >
                    {{ headers[header.column.id] }}
                    <ng-icon
                      [name]="sortIcon(header.column.getIsSorted())"
                      class="text-muted-foreground"
                      size="14"
                      aria-hidden="true"
                    />
                  </button>
                </th>
              }
            </tr>
          }
        </thead>
        <tbody hlmTBody>
          @for (row of table.getRowModel().rows; track row.id) {
            @let observable = row.original;
            @let mark = fpMark()(observable);
            @let key = keyOf(observable);
            <tr
              hlmTr
              [class.cursor-pointer]="openable()"
              [class.bg-muted]="openable() && key === selectedKey()"
              [class.text-muted-foreground]="!!mark"
              [attr.data-false-positive]="mark ? 'true' : null"
              (click)="openable() && open.emit(observable)"
            >
              @if (selectable()) {
                <td hlmTd (click)="$event.stopPropagation()">
                  <hlm-checkbox
                    [aria-label]="'Select ' + observable.value"
                    [checked]="selected().includes(key)"
                    (checkedChange)="toggle(key, $event)"
                  />
                </td>
              }
              <td hlmTd class="max-w-md">
                <div class="flex min-w-0 items-center gap-2">
                  @if (openable()) {
                    <button
                      type="button"
                      class="block max-w-64 truncate text-left font-mono text-xs underline-offset-4 hover:underline"
                      [class.line-through]="!!mark"
                      [title]="observable.value"
                      [attr.aria-label]="'Show details of ' + observable.value"
                      (click)="$event.stopPropagation(); open.emit(observable)"
                    >
                      {{ observable.value }}
                    </button>
                  } @else {
                    <span
                      class="block max-w-64 truncate font-mono text-xs"
                      [class.line-through]="!!mark"
                      [title]="observable.value"
                      >{{ observable.value }}</span
                    >
                  }
                  @if (mark) {
                    <button
                      type="button"
                      (click)="$event.stopPropagation()"
                      hlmBadge
                      variant="outline"
                      class="text-muted-foreground shrink-0 cursor-help font-normal"
                      [hlmTooltip]="markText(mark)"
                      [attr.aria-label]="'False positive. ' + markText(mark)"
                    >
                      False positive{{ mark.scope === 'org' ? ' · all Queries' : '' }}
                    </button>
                  }
                  @if (observable.matchesAsset) {
                    <span hlmBadge variant="secondary" class="shrink-0" title="Matches an Asset"
                      >Asset</span
                    >
                  }
                </div>
              </td>
              <td hlmTd class="whitespace-nowrap">
                <span
                  hlmBadge
                  [variant]="markTracked() && isTracked(observable.type) ? 'secondary' : 'outline'"
                  >{{ typeLabels[observable.type] }}</span
                >
                @if (markTracked() && isTracked(observable.type)) {
                  <span class="text-muted-foreground ms-1.5 text-xs">tracked</span>
                }
              </td>
              <td hlmTd class="whitespace-nowrap">
                {{ observable.firstSeen | date: 'MMM d, HH:mm' }}
              </td>
              <td hlmTd class="whitespace-nowrap">
                {{ observable.lastSeen | date: 'MMM d, HH:mm' }}
              </td>
              <td hlmTd class="text-right tabular-nums">{{ observable.timesSeen | number }}</td>
            </tr>
          } @empty {
            <tr hlmTr>
              <td
                hlmTd
                [attr.colspan]="selectable() ? 6 : 5"
                class="text-muted-foreground h-24 text-center"
              >
                <ng-content select="[empty]" />
              </td>
            </tr>
          }
        </tbody>
      </table>
    </div>

    @if (rowCount() > pageSize) {
      <nav
        class="flex flex-wrap items-center justify-between gap-3 pt-4 text-sm"
        aria-label="Observable pages"
      >
        <p class="text-muted-foreground tabular-nums" aria-live="polite">
          {{ rangeStart() }}–{{ rangeEnd() }} of {{ rowCount() }}
        </p>
        <div class="flex items-center gap-2">
          <button
            hlmBtn
            variant="outline"
            size="sm"
            type="button"
            [disabled]="!table.getCanPreviousPage()"
            (click)="pageIndexChange.emit(pageIndex() - 1)"
          >
            <ng-icon name="lucideChevronLeft" aria-hidden="true" />Previous
          </button>
          <span class="tabular-nums">Page {{ pageIndex() + 1 }} of {{ table.getPageCount() }}</span>
          <button
            hlmBtn
            variant="outline"
            size="sm"
            type="button"
            [disabled]="!table.getCanNextPage()"
            (click)="pageIndexChange.emit(pageIndex() + 1)"
          >
            Next<ng-icon name="lucideChevronRight" aria-hidden="true" />
          </button>
        </div>
      </nav>
    }
  `,
})
export class QueryObservablesTable {
  readonly rows = input.required<readonly MockObservable[]>();
  readonly sorting = input.required<SortingState>();
  readonly pageIndex = input(0);
  readonly trackedTypes = input<readonly ObservableType[]>([]);
  readonly markTracked = input(false);
  /** Server paging: all matching Observables; `rows` is then one page, sorted by the server. */
  readonly total = input<number | undefined>(undefined);
  /** Show the checkbox column (selection for marking False positives). */
  readonly selectable = input(true);
  /** Keys (`observableKey`) of the selected Observables. */
  readonly selected = model<readonly string[]>([]);
  /** The false positive mark that applies to an Observable, if any. */
  readonly fpMark = input<(observable: MockObservable) => FalsePositiveMark | undefined>(
    () => undefined,
  );
  /** Rows open the Observable's side panel (`open`); off for prototype Queries, which have no sightings. */
  readonly openable = input(false);
  /** Key (`observableKey`) of the Observable shown in the side panel (highlighted). */
  readonly selectedKey = input<string | null>(null);
  readonly sortingChange = output<SortingState>();
  readonly pageIndexChange = output<number>();
  readonly open = output<MockObservable>();

  protected readonly pageSize = QUERY_OBSERVABLES_PAGE_SIZE;
  protected readonly rowCount = computed(() => this.total() ?? this.rows().length);

  protected readonly table = injectTable(() => ({
    features,
    columns,
    data: [...this.rows()],
    autoResetPageIndex: false,
    manualSorting: this.total() !== undefined,
    manualPagination: this.total() !== undefined,
    rowCount: this.total(),
    state: {
      sorting: this.sorting(),
      pagination: { pageIndex: this.pageIndex(), pageSize: QUERY_OBSERVABLES_PAGE_SIZE },
    },
    onSortingChange: (updater) => {
      this.sortingChange.emit(typeof updater === 'function' ? updater(this.sorting()) : updater);
    },
  }));

  protected readonly headers = HEADERS;
  protected readonly typeLabels = OBSERVABLE_TYPE_LABELS;

  protected readonly pageRows = computed(() =>
    this.table.getRowModel().rows.map((r) => r.original),
  );
  protected readonly allOnPageSelected = computed(() => {
    const keys = this.pageRows().map((i) => this.keyOf(i));
    return keys.length > 0 && keys.every((k) => this.selected().includes(k));
  });

  protected readonly someOnPageSelected = computed(
    () =>
      !this.allOnPageSelected() &&
      this.pageRows().some((i) => this.selected().includes(this.keyOf(i))),
  );

  protected keyOf(observable: MockObservable): string {
    return observableKey(observable.type, observable.value);
  }

  protected toggle(key: string, checked: boolean): void {
    this.selected.update((keys) =>
      checked ? [...keys.filter((k) => k !== key), key] : keys.filter((k) => k !== key),
    );
  }

  protected selectPage(checked: boolean): void {
    const page = this.pageRows().map((i) => this.keyOf(i));
    this.selected.update((keys) =>
      checked ? [...new Set([...keys, ...page])] : keys.filter((k) => !page.includes(k)),
    );
  }

  protected markText(mark: FalsePositiveMark): string {
    const scope = mark.scope === 'org' ? 'All Queries' : 'This Query';
    const when = mark.at.toLocaleDateString('en', { month: 'short', day: 'numeric' });
    return `${FP_REASON_LABELS[mark.reason]} · ${scope} · by ${mark.by}, ${when}${mark.note ? ` — ${mark.note}` : ''}`;
  }

  protected isTracked(type: ObservableType): boolean {
    return this.trackedTypes().includes(type);
  }

  protected rangeStart(): number {
    return this.pageIndex() * QUERY_OBSERVABLES_PAGE_SIZE + 1;
  }

  protected rangeEnd(): number {
    return Math.min(this.rowCount(), (this.pageIndex() + 1) * QUERY_OBSERVABLES_PAGE_SIZE);
  }

  protected ariaSort(sorted: false | 'asc' | 'desc'): string | null {
    return sorted === 'asc' ? 'ascending' : sorted === 'desc' ? 'descending' : null;
  }

  protected sortIcon(sorted: false | 'asc' | 'desc'): string {
    return sorted === 'asc'
      ? 'lucideArrowUp'
      : sorted === 'desc'
        ? 'lucideArrowDown'
        : 'lucideArrowUpDown';
  }
}
