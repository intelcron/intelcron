import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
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
import { HlmTableImports } from '@spartan-ng/helm/table';
import { OBSERVABLE_TYPE_LABELS, type ObservableType } from '../../mock/query-detail';
import { timeAgo } from '../queries/format';

/** A member Query as a view Observable row shows it. */
export interface ViewObservableQueryRef {
  id: string;
  name: string;
  connectorLabel: string;
}

/** One row of a Unified view's Observables tab (from GET /unified-views/{id}/observables). */
export interface ViewObservableRow {
  /** type + value, unique */
  key: string;
  type: ObservableType;
  value: string;
  /** The member Queries that found it, and the first. */
  foundBy: ViewObservableQueryRef[];
  firstFoundBy: ViewObservableQueryRef;
  firstSeen: Date;
  lastSeen: Date;
  /** Marked for the Organization, or by every member Query that found it. */
  falsePositive: boolean;
  /** It matches an Asset of the Organization. */
  matchesAsset: boolean;
}

export const VIEW_OBSERVABLES_PAGE_SIZE = 50;

const features = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
  sortedRowModel: createSortedRowModel(),
  paginatedRowModel: createPaginatedRowModel(),
  sortFns: { alphanumeric: sortFn_alphanumeric, basic: sortFn_basic },
});

const column = createColumnHelper<typeof features, ViewObservableRow>();

const columns = column.columns([
  column.accessor('value', { id: 'observable', header: 'Observable', sortFn: 'alphanumeric' }),
  column.accessor((r) => OBSERVABLE_TYPE_LABELS[r.type], {
    id: 'type',
    header: 'Type',
    sortFn: 'alphanumeric',
  }),
  column.accessor((r) => r.foundBy.length, {
    id: 'queries',
    header: 'Found by',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
  column.accessor((r) => r.firstFoundBy.name, {
    id: 'firstFoundBy',
    header: 'First found by',
    enableSorting: false,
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
]);

const HEADERS: Record<string, string> = {
  observable: 'Observable',
  type: 'Type',
  queries: 'Found by',
  firstFoundBy: 'First found by',
  firstSeen: 'First seen',
  lastSeen: 'Last seen',
};

/**
 * A Unified view's Observable table (TanStack Table v9 with manual sorting and paging: the rows are one page from the API;
 * Spartan helm table), modelled on the Observables overview table: Found by lists the member Queries (sorted by how many),
 * First found by the earliest one. Presentational: sorting and page index are controlled by the parent (the URL); a
 * click on a row (or the Observable button, for keyboard users) emits `open`.
 */
@Component({
  selector: 'app-view-observables-table',
  imports: [DatePipe, NgIcon, HlmBadgeImports, HlmButtonImports, HlmTableImports],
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
          Distinct Observables of this Unified view
        </caption>
        <thead hlmTHead>
          @for (group of table.getHeaderGroups(); track group.id) {
            <tr hlmTr>
              @for (header of group.headers; track header.id) {
                <th hlmTh scope="col" [attr.aria-sort]="ariaSort(header.column.getIsSorted())">
                  @if (!header.column.getCanSort()) {
                    {{ headers[header.column.id] }}
                  } @else {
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
                  }
                </th>
              }
            </tr>
          }
        </thead>
        <tbody hlmTBody>
          @for (row of table.getRowModel().rows; track row.id) {
            @let observable = row.original;
            <tr
              hlmTr
              class="cursor-pointer"
              [class.bg-muted]="observable.key === selectedKey()"
              [class.text-muted-foreground]="observable.falsePositive"
              [attr.data-false-positive]="observable.falsePositive ? 'true' : null"
              (click)="open.emit(observable)"
            >
              <td hlmTd class="max-w-md">
                <div class="flex min-w-0 items-center gap-2">
                  <button
                    type="button"
                    class="block max-w-64 truncate text-left font-mono text-xs underline-offset-4 hover:underline"
                    [class.line-through]="observable.falsePositive"
                    [title]="observable.value"
                    [attr.aria-label]="'Show details of ' + observable.value"
                    (click)="$event.stopPropagation(); open.emit(observable)"
                  >
                    {{ observable.value }}
                  </button>
                  @if (observable.falsePositive) {
                    <span
                      hlmBadge
                      variant="outline"
                      class="text-muted-foreground shrink-0 font-normal"
                      >False positive</span
                    >
                  }
                  @if (observable.matchesAsset) {
                    <span hlmBadge variant="secondary" class="shrink-0" title="Matches an Asset"
                      >Asset</span
                    >
                  }
                </div>
              </td>
              <td hlmTd>
                <span hlmBadge variant="outline">{{ typeLabels[observable.type] }}</span>
              </td>
              <td hlmTd>
                <ul
                  class="flex flex-wrap gap-1"
                  [attr.aria-label]="'Found by ' + observable.foundBy.length"
                >
                  @for (q of observable.foundBy; track q.id) {
                    <li>
                      <span hlmBadge variant="secondary" class="font-normal" [title]="q.name">{{
                        q.connectorLabel
                      }}</span>
                    </li>
                  }
                </ul>
              </td>
              <td hlmTd class="max-w-48 truncate" [title]="observable.firstFoundBy.name">
                {{ observable.firstFoundBy.name }}
              </td>
              <td hlmTd class="whitespace-nowrap">{{ observable.firstSeen | date: 'MMM d, y' }}</td>
              <td
                hlmTd
                class="whitespace-nowrap"
                [title]="(observable.lastSeen | date: 'MMM d, y, HH:mm') ?? ''"
              >
                {{ timeAgo(observable.lastSeen) }}
              </td>
            </tr>
          } @empty {
            <tr hlmTr>
              <td hlmTd colspan="6" class="text-muted-foreground h-24 text-center">
                <ng-content select="[empty]" />
              </td>
            </tr>
          }
        </tbody>
      </table>
    </div>

    @if (total() > pageSize) {
      <nav
        class="flex flex-wrap items-center justify-between gap-3 pt-4 text-sm"
        aria-label="View Observable pages"
      >
        <p class="text-muted-foreground tabular-nums" aria-live="polite">
          {{ rangeStart() }}–{{ rangeEnd() }} of {{ total() }}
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
export class ViewObservablesTable {
  readonly rows = input.required<ViewObservableRow[]>();
  /** All matching Observables (the rows are one page of them). */
  readonly total = input.required<number>();
  readonly sorting = input.required<SortingState>();
  readonly pageIndex = input(0);
  /** Key of the Observable shown in the side panel (highlighted). */
  readonly selectedKey = input<string | null>(null);
  readonly sortingChange = output<SortingState>();
  readonly pageIndexChange = output<number>();
  readonly open = output<ViewObservableRow>();

  protected readonly pageSize = VIEW_OBSERVABLES_PAGE_SIZE;

  protected readonly table = injectTable(() => ({
    features,
    columns,
    data: this.rows(),
    autoResetPageIndex: false,
    manualSorting: true,
    manualPagination: true,
    rowCount: this.total(),
    state: {
      sorting: this.sorting(),
      pagination: { pageIndex: this.pageIndex(), pageSize: VIEW_OBSERVABLES_PAGE_SIZE },
    },
    onSortingChange: (updater) => {
      this.sortingChange.emit(typeof updater === 'function' ? updater(this.sorting()) : updater);
    },
  }));

  protected readonly headers = HEADERS;
  protected readonly typeLabels = OBSERVABLE_TYPE_LABELS;
  protected readonly timeAgo = (date: Date) => timeAgo(date, new Date());

  protected rangeStart(): number {
    return this.pageIndex() * VIEW_OBSERVABLES_PAGE_SIZE + 1;
  }

  protected rangeEnd(): number {
    return Math.min(this.total(), (this.pageIndex() + 1) * VIEW_OBSERVABLES_PAGE_SIZE);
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
