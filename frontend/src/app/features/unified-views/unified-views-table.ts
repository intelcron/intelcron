import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideArrowDown,
  lucideArrowUp,
  lucideArrowUpDown,
  lucideCirclePause,
} from '@ng-icons/lucide';
import {
  createColumnHelper,
  createSortedRowModel,
  injectTable,
  rowSortingFeature,
  sortFn_alphanumeric,
  sortFn_basic,
  type SortingState,
  tableFeatures,
} from '@tanstack/angular-table';
import { HlmAvatarImports } from '@spartan-ng/helm/avatar';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { timeAgo } from '../queries/format';
import type { ViewRow } from './view-rows';

const features = tableFeatures({
  rowSortingFeature,
  sortedRowModel: createSortedRowModel(),
  sortFns: { alphanumeric: sortFn_alphanumeric, basic: sortFn_basic },
});

const column = createColumnHelper<typeof features, ViewRow>();

/** The columns the table sorts on (ids), for the page's `sort` URL parameter. */
export const VIEW_SORT_FIELDS = [
  'name',
  'queries',
  'connectors',
  'distinctObservables',
  'overlap',
  'author',
  'lastUpdated',
] as const;
export type ViewSortField = (typeof VIEW_SORT_FIELDS)[number];

const columns = column.columns([
  column.accessor('name', { header: 'Name', sortFn: 'alphanumeric' }),
  column.accessor('queryCount', {
    id: 'queries',
    header: 'Queries',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
  column.accessor((r) => r.connectorLabels.join(', '), {
    id: 'connectors',
    header: 'Connectors',
    sortFn: 'alphanumeric',
  }),
  column.accessor((r) => r.distinctObservables ?? -1, {
    id: 'distinctObservables',
    header: 'Distinct Observables',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
  column.accessor((r) => r.overlapPct ?? -1, {
    id: 'overlap',
    header: 'Overlap',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
  column.accessor((r) => r.author.displayName, {
    id: 'author',
    header: 'Author',
    sortFn: 'alphanumeric',
  }),
  column.accessor((r) => r.lastUpdated?.getTime() ?? 0, {
    id: 'lastUpdated',
    header: 'Last updated',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
]);

const HEADERS: Record<string, string> = {
  name: 'Name',
  queries: 'Queries',
  connectors: 'Connectors',
  distinctObservables: 'Distinct Observables',
  overlap: 'Overlap',
  author: 'Author',
  lastUpdated: 'Last updated',
};

const NUMERIC = new Set(['queries', 'distinctObservables', 'overlap']);

/**
 * Unified views overview table (TanStack Table v9, Spartan helm table), same pattern as the Queries table.
 * Presentational: rows in; the name links to the view, and a click anywhere on a row emits `open`.
 */
@Component({
  selector: 'app-unified-views-table',
  imports: [DecimalPipe, RouterLink, NgIcon, HlmTableImports, HlmBadgeImports, HlmAvatarImports],
  providers: [
    provideIcons({ lucideArrowDown, lucideArrowUp, lucideArrowUpDown, lucideCirclePause }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div hlmTableContainer>
      <table hlmTable>
        <caption class="sr-only">
          Unified views
        </caption>
        <thead hlmTHead>
          @for (group of table.getHeaderGroups(); track group.id) {
            <tr hlmTr>
              @for (header of group.headers; track header.id) {
                <th
                  hlmTh
                  scope="col"
                  [class.text-right]="isNumeric(header.column.id)"
                  [attr.aria-sort]="ariaSort(header.column.getIsSorted())"
                >
                  @if (header.column.getCanSort()) {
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
                  } @else {
                    {{ headers[header.column.id] }}
                  }
                </th>
              }
            </tr>
          }
        </thead>
        <tbody hlmTBody>
          @for (row of table.getRowModel().rows; track row.id) {
            @let v = row.original;
            <tr hlmTr class="cursor-pointer" (click)="open.emit(v.id)">
              @for (cell of row.getAllCells(); track cell.id) {
                <td
                  hlmTd
                  [class.max-w-96]="cell.column.id === 'name'"
                  [class.text-right]="isNumeric(cell.column.id)"
                >
                  @switch (cell.column.id) {
                    @case ('name') {
                      <span class="flex items-center gap-2">
                        <a
                          [routerLink]="['/unified-views', v.id]"
                          class="min-w-0 truncate font-medium underline-offset-4 hover:underline"
                          [title]="v.name"
                          (click)="$event.stopPropagation()"
                          >{{ v.name }}</a
                        >
                        @if (v.pausedQueries) {
                          <span
                            hlmBadge
                            variant="outline"
                            class="text-warning border-warning/40 shrink-0 gap-1"
                            [title]="'Paused Queries stay in the view; their Observables are not updated.'"
                          >
                            <ng-icon name="lucideCirclePause" aria-hidden="true" />{{
                              v.pausedQueries
                            }}
                            paused
                          </span>
                        }
                      </span>
                      <span
                        class="text-muted-foreground block truncate text-xs"
                        [title]="v.queryNames.join(' · ')"
                      >
                        {{ v.queryNames.join(' · ') }}
                      </span>
                    }
                    @case ('queries') {
                      <span class="tabular-nums" [title]="v.queryNames.join('\\n')">{{
                        v.queryCount
                      }}</span>
                    }
                    @case ('connectors') {
                      <ul
                        class="flex flex-wrap gap-1"
                        [attr.aria-label]="'Connectors of ' + v.name"
                      >
                        @for (c of v.connectorLabels; track c) {
                          <li>
                            <span hlmBadge variant="secondary">{{ c }}</span>
                          </li>
                        }
                      </ul>
                    }
                    @case ('distinctObservables') {
                      @if (v.distinctObservables === undefined) {
                        <span class="text-muted-foreground" title="Coming soon">—</span>
                      } @else {
                        <span class="tabular-nums">{{ v.distinctObservables | number }}</span>
                      }
                    }
                    @case ('overlap') {
                      @if (v.overlapPct === undefined) {
                        <span class="text-muted-foreground" title="Coming soon">—</span>
                      } @else {
                        <span
                          class="tabular-nums"
                          title="Share of distinct Observables found by more than one member Query"
                          >{{ v.overlapPct }}%</span
                        >
                      }
                    }
                    @case ('author') {
                      <span class="inline-flex items-center gap-2 whitespace-nowrap">
                        <hlm-avatar size="sm" aria-hidden="true">
                          <span hlmAvatarFallback>{{ v.author.initials }}</span>
                        </hlm-avatar>
                        {{ v.author.displayName }}
                      </span>
                    }
                    @case ('lastUpdated') {
                      <span class="text-muted-foreground whitespace-nowrap">{{
                        v.lastUpdated ? timeAgo(v.lastUpdated) : 'Never'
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
export class UnifiedViewsTable {
  readonly rows = input.required<ViewRow[]>();
  /** Controlled by the parent (kept in the URL). */
  readonly sorting = input.required<SortingState>();
  /** Unified view id of a clicked row. */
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

  protected readonly headers = HEADERS;
  protected readonly columnCount = columns.length;
  protected readonly timeAgo = timeAgo;

  protected isNumeric(id: string): boolean {
    return NUMERIC.has(id);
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
