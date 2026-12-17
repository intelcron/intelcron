import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideArrowDown, lucideArrowUp, lucideArrowUpDown, lucideClock } from '@ng-icons/lucide';
import {
  createColumnHelper,
  createSortedRowModel,
  injectTable,
  rowSortingFeature,
  sortFn_alphanumeric,
  sortFn_basic,
  sortFn_datetime,
  type SortingState,
  tableFeatures,
} from '@tanstack/angular-table';
import { HlmAvatarImports } from '@spartan-ng/helm/avatar';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { timeAgo } from './format';
import type { QueryRow } from './query-rows';

const features = tableFeatures({
  rowSortingFeature,
  sortedRowModel: createSortedRowModel(),
  sortFns: { alphanumeric: sortFn_alphanumeric, basic: sortFn_basic, datetime: sortFn_datetime },
});

const column = createColumnHelper<typeof features, QueryRow>();

/** The columns the table sorts on (ids), for the page's `sort` URL parameter. */
export const QUERY_SORT_FIELDS = [
  'name',
  'status',
  'connector',
  'schedule',
  'author',
  'lastRun',
] as const;
export type QuerySortField = (typeof QUERY_SORT_FIELDS)[number];

/** Column order and headers; cells are rendered in the template per column id. */
const columns = column.columns([
  column.accessor('name', { header: 'Name', sortFn: 'alphanumeric' }),
  column.accessor((r) => r.labels.join(', '), {
    id: 'labels',
    header: 'Labels',
    enableSorting: false,
  }),
  column.accessor('status', { header: 'Status', sortFn: 'alphanumeric' }),
  column.accessor('connectorLabel', {
    id: 'connector',
    header: 'Connector',
    sortFn: 'alphanumeric',
  }),
  column.accessor('scheduleHours', { id: 'schedule', header: 'Schedule', sortFn: 'basic' }),
  column.accessor((r) => r.author.displayName, {
    id: 'author',
    header: 'Author',
    sortFn: 'alphanumeric',
  }),
  column.accessor((r) => r.lastRunAt?.getTime() ?? 0, {
    id: 'lastRun',
    header: 'Last Run',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
]);

/**
 * Queries overview table (TanStack Table v9 for sorting, ADR-0002; rendered with Spartan helm table).
 * Presentational: rows in; the name links to the Query, and a click anywhere on a row emits `open`. Sorting is
 * controlled by the parent (kept in the URL).
 */
@Component({
  selector: 'app-queries-table',
  imports: [RouterLink, NgIcon, HlmTableImports, HlmBadgeImports, HlmAvatarImports],
  providers: [provideIcons({ lucideArrowDown, lucideArrowUp, lucideArrowUpDown, lucideClock })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div hlmTableContainer>
      <table hlmTable>
        <caption class="sr-only">
          Queries
        </caption>
        <thead hlmTHead>
          @for (group of table.getHeaderGroups(); track group.id) {
            <tr hlmTr>
              @for (header of group.headers; track header.id) {
                <th hlmTh scope="col" [attr.aria-sort]="ariaSort(header.column.getIsSorted())">
                  @if (header.column.getCanSort()) {
                    <button
                      type="button"
                      class="hover:text-foreground -mx-1 inline-flex items-center gap-1 rounded px-1 focus-visible:outline-2"
                      (click)="header.column.toggleSorting()"
                    >
                      {{ headerLabel(header.column.id) }}
                      <ng-icon
                        [name]="sortIcon(header.column.getIsSorted())"
                        class="text-muted-foreground"
                        size="14"
                        aria-hidden="true"
                      />
                    </button>
                  } @else {
                    {{ headerLabel(header.column.id) }}
                  }
                </th>
              }
            </tr>
          }
        </thead>
        <tbody hlmTBody>
          @for (row of table.getRowModel().rows; track row.id) {
            @let q = row.original;
            <tr hlmTr class="cursor-pointer" (click)="open.emit(q.id)">
              @for (cell of row.getAllCells(); track cell.id) {
                <td hlmTd [class.max-w-80]="cell.column.id === 'name'">
                  @switch (cell.column.id) {
                    @case ('name') {
                      <a
                        [routerLink]="['/queries', q.id]"
                        class="block truncate font-medium underline-offset-4 hover:underline"
                        [title]="q.name"
                        (click)="$event.stopPropagation()"
                        >{{ q.name }}</a
                      >
                      <code
                        class="text-muted-foreground block truncate font-mono text-xs"
                        [title]="q.query"
                        >{{ q.query }}</code
                      >
                    }
                    @case ('labels') {
                      <ul class="flex flex-wrap gap-1" [attr.aria-label]="'Labels of ' + q.name">
                        @for (label of q.labels; track label) {
                          <li>
                            <span hlmBadge variant="secondary">{{ label }}</span>
                          </li>
                        }
                      </ul>
                    }
                    @case ('status') {
                      @if (q.status === 'active') {
                        <span
                          hlmBadge
                          variant="outline"
                          class="text-success border-success/40 gap-1.5"
                        >
                          <span class="bg-success size-1.5 rounded-full" aria-hidden="true"></span
                          >Active
                        </span>
                      } @else {
                        <span
                          hlmBadge
                          variant="outline"
                          class="text-warning border-warning/40 gap-1.5"
                        >
                          <span class="bg-warning size-1.5 rounded-full" aria-hidden="true"></span
                          >Paused
                        </span>
                      }
                    }
                    @case ('connector') {
                      {{ q.connectorLabel }}
                    }
                    @case ('schedule') {
                      <span class="inline-flex items-center gap-1.5 whitespace-nowrap">
                        <ng-icon
                          name="lucideClock"
                          class="text-muted-foreground"
                          aria-hidden="true"
                        />{{ q.schedule }}
                      </span>
                    }
                    @case ('author') {
                      <span class="inline-flex items-center gap-2 whitespace-nowrap">
                        <hlm-avatar size="sm" aria-hidden="true">
                          <span hlmAvatarFallback>{{ q.author.initials }}</span>
                        </hlm-avatar>
                        {{ q.author.displayName }}
                      </span>
                    }
                    @case ('lastRun') {
                      <span class="text-muted-foreground whitespace-nowrap">{{
                        q.lastRunAt ? timeAgo(q.lastRunAt) : 'Never'
                      }}</span>
                    }
                  }
                </td>
              }
            </tr>
          } @empty {
            <tr hlmTr>
              <td hlmTd [attr.colspan]="columnCount" class="text-muted-foreground h-24 text-center">
                <ng-content select="[empty]" />
              </td>
            </tr>
          }
        </tbody>
      </table>
    </div>
  `,
})
export class QueriesTable {
  readonly rows = input.required<QueryRow[]>();
  readonly sorting = input.required<SortingState>();
  /** Query id of a clicked row. */
  readonly open = output<string>();
  readonly sortingChange = output<SortingState>();

  protected readonly table = injectTable(() => ({
    features,
    columns,
    data: this.rows(),
    state: { sorting: this.sorting() },
    onSortingChange: (updater) => {
      this.sortingChange.emit(typeof updater === 'function' ? updater(this.sorting()) : updater);
    },
  }));

  protected readonly columnCount = columns.length;
  /** How long ago, from now (the table shows real Queries, not the prototype's fixed time). */
  protected timeAgo(date: Date): string {
    return timeAgo(date, new Date());
  }

  private readonly headers: Record<string, string> = {
    name: 'Name',
    labels: 'Labels',
    status: 'Status',
    connector: 'Connector',
    schedule: 'Schedule',
    author: 'Author',
    lastRun: 'Last Run',
  };

  protected headerLabel(id: string): string {
    return this.headers[id] ?? id;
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
