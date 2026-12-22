import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, model, output } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideArrowDown,
  lucideArrowUp,
  lucideArrowUpDown,
  lucideChevronLeft,
  lucideChevronRight,
  lucidePencil,
  lucideTrash2,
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
import { ASSET_TYPE_LABELS, type Asset } from '../../data-access/assets-api';
import { timeAgo } from '../queries/format';

export const ASSETS_PAGE_SIZE = 50;

/** The columns the API sorts on (`sort=value.asc`, …). */
export const ASSET_SORT_FIELDS = ['value', 'organization', 'updatedAt'] as const;
export type AssetSortField = (typeof ASSET_SORT_FIELDS)[number];

const features = tableFeatures({
  rowSortingFeature,
  rowPaginationFeature,
  sortedRowModel: createSortedRowModel(),
  paginatedRowModel: createPaginatedRowModel(),
  sortFns: { alphanumeric: sortFn_alphanumeric, basic: sortFn_basic },
});

const column = createColumnHelper<typeof features, Asset>();

const columns = column.columns([
  column.accessor('value', { id: 'value', header: 'Asset', sortFn: 'alphanumeric' }),
  column.accessor('organization', {
    id: 'organization',
    header: 'Organization',
    sortFn: 'alphanumeric',
  }),
  column.accessor('updatedAt', {
    id: 'updatedAt',
    header: 'Last changed',
    sortFn: 'basic',
    sortDescFirst: true,
  }),
]);

const HEADERS: Record<string, string> = {
  value: 'Asset',
  organization: 'Organization',
  updatedAt: 'Last changed',
};

/**
 * The Organization's Assets, one page from the API (TanStack Table with manual sorting and paging; Spartan helm
 * table): value with its type, organization, Labels and silenced, how many Observables match it, and who changed it
 * last. With `manageable`, a
 * checkbox column (two-way `selected` ids, for bulk actions) and Edit / Delete per row. Presentational.
 */
@Component({
  selector: 'app-assets-table',
  imports: [
    DatePipe,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCheckboxImports,
    HlmTableImports,
  ],
  providers: [
    provideIcons({
      lucideArrowDown,
      lucideArrowUp,
      lucideArrowUpDown,
      lucideChevronLeft,
      lucideChevronRight,
      lucidePencil,
      lucideTrash2,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div hlmTableContainer>
      <table hlmTable>
        <caption class="sr-only">
          Assets
        </caption>
        <thead hlmTHead>
          @for (group of table.getHeaderGroups(); track group.id) {
            <tr hlmTr>
              @if (manageable()) {
                <th hlmTh scope="col" class="w-10">
                  <hlm-checkbox
                    aria-label="Select all Assets on this page"
                    [checked]="allOnPageSelected()"
                    [indeterminate]="someOnPageSelected()"
                    [disabled]="!rows().length"
                    (checkedChange)="selectPage($event)"
                  />
                </th>
              }
              @for (header of group.headers; track header.id) {
                <th hlmTh scope="col" [attr.aria-sort]="ariaSort(header.column.getIsSorted())">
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
                @if (header.column.id === 'organization') {
                  <th hlmTh scope="col">Labels</th>
                  <th
                    hlmTh
                    scope="col"
                    class="text-right"
                    title="Observables of the Organization that match the Asset"
                  >
                    Matching Observables
                  </th>
                }
              }
              @if (manageable()) {
                <th hlmTh scope="col"><span class="sr-only">Actions</span></th>
              }
            </tr>
          }
        </thead>
        <tbody hlmTBody>
          @for (row of table.getRowModel().rows; track row.id) {
            @let asset = row.original;
            <tr hlmTr [attr.data-silenced]="asset.silenced ? 'true' : null">
              @if (manageable()) {
                <td hlmTd>
                  <hlm-checkbox
                    [aria-label]="'Select ' + asset.value"
                    [checked]="selected().includes(asset.id)"
                    (checkedChange)="toggle(asset.id, $event)"
                  />
                </td>
              }
              <td hlmTd class="max-w-md">
                <div class="flex min-w-0 flex-wrap items-center gap-2">
                  <span class="block max-w-72 truncate font-mono text-xs" [title]="asset.value">{{
                    asset.value
                  }}</span>
                  <span hlmBadge variant="outline">{{ typeLabels[asset.type] }}</span>
                  @if (asset.silenced) {
                    <span
                      hlmBadge
                      variant="outline"
                      class="text-muted-foreground font-normal"
                      title="Matches, but raises no Asset hit Alerts"
                      >Silenced</span
                    >
                  }
                </div>
                @if (asset.description) {
                  <p
                    class="text-muted-foreground mt-1 max-w-xs truncate text-xs"
                    [title]="asset.description"
                  >
                    {{ asset.description }}
                  </p>
                }
              </td>
              <td hlmTd>{{ asset.organization }}</td>
              <td hlmTd>
                @if (asset.labels.length) {
                  <ul class="flex flex-wrap gap-1" [attr.aria-label]="'Labels of ' + asset.value">
                    @for (label of asset.labels; track label) {
                      <li>
                        <span hlmBadge variant="secondary">{{ label }}</span>
                      </li>
                    }
                  </ul>
                } @else {
                  <span class="text-muted-foreground" aria-label="No Labels">—</span>
                }
              </td>
              <td hlmTd class="text-right tabular-nums">
                {{ (asset.matches ?? 0).toLocaleString('en-US') }}
              </td>
              <td hlmTd [title]="(asset.updatedAt | date: 'MMM d, y, HH:mm') ?? ''">
                <span class="block whitespace-nowrap">{{ timeAgo(asset.updatedAt) }}</span>
                <span class="text-muted-foreground block text-xs"
                  >by {{ asset.updatedBy.displayName }}</span
                >
              </td>
              @if (manageable()) {
                <td hlmTd class="text-right whitespace-nowrap">
                  <button
                    hlmBtn
                    variant="ghost"
                    size="icon-sm"
                    type="button"
                    [attr.aria-label]="'Edit ' + asset.value"
                    (click)="edit.emit(asset)"
                  >
                    <ng-icon name="lucidePencil" aria-hidden="true" />
                  </button>
                  <button
                    hlmBtn
                    variant="ghost"
                    size="icon-sm"
                    type="button"
                    [attr.aria-label]="'Delete ' + asset.value"
                    (click)="remove.emit(asset)"
                  >
                    <ng-icon name="lucideTrash2" aria-hidden="true" />
                  </button>
                </td>
              }
            </tr>
          } @empty {
            <tr hlmTr>
              <td
                hlmTd
                [attr.colspan]="manageable() ? 7 : 5"
                class="text-muted-foreground h-24 text-center"
              >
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
        aria-label="Asset pages"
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
export class AssetsTable {
  readonly rows = input.required<Asset[]>();
  /** All matching Assets (the rows are one page of them). */
  readonly total = input.required<number>();
  readonly sorting = input.required<SortingState>();
  readonly pageIndex = input(0);
  /** Analysts and Admins: selection, Edit and Delete. */
  readonly manageable = input(false);
  /** Ids of the selected Assets (also on other pages). */
  readonly selected = model<readonly string[]>([]);
  readonly sortingChange = output<SortingState>();
  readonly pageIndexChange = output<number>();
  readonly edit = output<Asset>();
  readonly remove = output<Asset>();

  protected readonly pageSize = ASSETS_PAGE_SIZE;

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
      pagination: { pageIndex: this.pageIndex(), pageSize: ASSETS_PAGE_SIZE },
    },
    onSortingChange: (updater) => {
      this.sortingChange.emit(typeof updater === 'function' ? updater(this.sorting()) : updater);
    },
  }));

  protected readonly headers = HEADERS;
  protected readonly typeLabels = ASSET_TYPE_LABELS;
  protected readonly timeAgo = (iso: string) => timeAgo(new Date(iso), new Date());

  protected readonly allOnPageSelected = computed(() => {
    const ids = this.rows().map((a) => a.id);
    return ids.length > 0 && ids.every((id) => this.selected().includes(id));
  });

  protected readonly someOnPageSelected = computed(
    () => !this.allOnPageSelected() && this.rows().some((a) => this.selected().includes(a.id)),
  );

  protected toggle(id: string, checked: boolean): void {
    this.selected.update((ids) =>
      checked ? [...ids.filter((i) => i !== id), id] : ids.filter((i) => i !== id),
    );
  }

  protected selectPage(checked: boolean): void {
    const page = this.rows().map((a) => a.id);
    this.selected.update((ids) =>
      checked ? [...new Set([...ids, ...page])] : ids.filter((i) => !page.includes(i)),
    );
  }

  protected rangeStart(): number {
    return this.pageIndex() * ASSETS_PAGE_SIZE + 1;
  }

  protected rangeEnd(): number {
    return Math.min(this.total(), (this.pageIndex() + 1) * ASSETS_PAGE_SIZE);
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
