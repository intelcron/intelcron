import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { Router, RouterLink } from '@angular/router';
import type { SortingState } from '@tanstack/angular-table';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucidePlus } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { FilterDialog, type FilterDialogResult, type FilterField } from 'ui';
import type { FacetValue } from '../../api/generated/models/facet-value';
import { AuthService } from '../../data-access/auth';
import { UnifiedViewsApi } from '../../data-access/unified-views-api';
import { CONNECTOR_LABELS, type ConnectorId } from '../../mock/query-tree';
import {
  fromSorting,
  injectUrlState,
  listParam,
  sortParam,
  textParam,
  toSorting,
  type UrlSort,
} from '../../routing/url-state';
import { UnifiedViewsTable, VIEW_SORT_FIELDS, type ViewSortField } from './unified-views-table';
import { toViewRow, type ViewFilters, type ViewRow } from './view-rows';

const CONNECTORS: readonly string[] = Object.keys(CONNECTOR_LABELS);
const DEFAULT_SORT: UrlSort<ViewSortField> = { id: 'name', desc: false };

/**
 * Unified views overview: same look and behaviour as the Queries overview (Filters dialog with search,
 * Connector and Author, applied by the server; a sortable table; both kept in the URL; click to open), plus
 * "New Unified view". Distinct Observables and Overlap show a dash until the views' Observable data is built.
 */
@Component({
  selector: 'app-unified-views-page',
  imports: [RouterLink, NgIcon, HlmButtonImports, HlmCardImports, FilterDialog, UnifiedViewsTable],
  providers: [provideIcons({ lucidePlus })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section hlmCard class="mx-auto max-w-7xl" aria-labelledby="views-title">
      <div hlmCardHeader class="flex flex-row flex-wrap items-start justify-between gap-4">
        <div class="space-y-1.5">
          <h2 hlmCardTitle id="views-title">All Unified views</h2>
          <p hlmCardDescription aria-live="polite">{{ summary() }}</p>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <ui-filter-dialog
            title="Filter Unified views"
            searchPlaceholder="View or member Query name…"
            [searchEnabled]="true"
            [fields]="filterFields()"
            [values]="filterValues()"
            [search]="state.q()"
            (applied)="applyFilters($event)"
          />
          @if (canCreate()) {
            <a hlmBtn size="sm" routerLink="/unified-views/new">
              <ng-icon name="lucidePlus" aria-hidden="true" />New Unified view
            </a>
          }
        </div>
      </div>

      <div hlmCardContent>
        @if (views.error()) {
          <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
            <p>The Unified views could not be loaded.</p>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="views.reload()">
              Try again
            </button>
          </div>
        } @else if (!views.hasValue()) {
          <p class="text-muted-foreground text-sm" aria-live="polite">Loading Unified views…</p>
        } @else {
          <app-unified-views-table
            [rows]="rows()"
            [sorting]="sorting()"
            (sortingChange)="setSorting($event)"
            (open)="openView($event)"
          >
            <span empty>
              @if (hasFilters()) {
                No Unified views match these filters.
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
                No Unified views yet.
                @if (canCreate()) {
                  <a routerLink="/unified-views/new" class="underline underline-offset-4"
                    >Create one</a
                  >
                  to combine Queries into one de-duplicated Observable list.
                }
              }
            </span>
          </app-unified-views-table>
        }
      </div>
    </section>
  `,
})
export class UnifiedViewsPage {
  private readonly router = inject(Router);
  protected readonly canCreate = inject(AuthService).canCreate;

  /** Search, filters (comma-separated values) and the table's sort, kept in the URL. */
  protected readonly state = injectUrlState({
    q: textParam(),
    connector: listParam(CONNECTORS),
    author: listParam(),
    sort: sortParam(VIEW_SORT_FIELDS, DEFAULT_SORT),
  });
  protected readonly sorting = computed<SortingState>(() => toSorting(this.state.sort()));

  private readonly api = inject(UnifiedViewsApi);

  protected readonly filters = computed<ViewFilters>(() => ({
    search: this.state.q(),
    connectors: this.state.connector(),
    authors: this.state.author(),
  }));

  /** GET /api/v1/unified-views with the filters from the URL (the server filters; the table sorts). */
  protected readonly views = rxResource({
    params: () => ({
      connector: this.state.connector().join(',') || undefined,
      author: this.state.author().join(',') || undefined,
      q: this.state.q().trim() || undefined,
      pageSize: 200,
    }),
    stream: ({ params }) => this.api.list(params),
  });
  private readonly page = computed(() => (this.views.hasValue() ? this.views.value() : undefined));
  protected readonly rows = computed<ViewRow[]>(() => (this.page()?.items ?? []).map(toViewRow));

  protected readonly hasFilters = computed(() => {
    const f = this.filters();
    return !!f.search.trim() || f.connectors.length > 0 || f.authors.length > 0;
  });
  protected readonly summary = computed(() => {
    const p = this.page();
    if (!p) {
      return 'Queries combined into one de-duplicated Observable list.';
    }
    const n = `${p.total} Unified ${p.total === 1 ? 'view' : 'views'}`;
    return this.hasFilters() ? `${n} match` : n;
  });

  protected readonly filterFields = computed<FilterField[]>(() => {
    const f = this.page()?.facets;
    const options = (values: readonly FacetValue[] | undefined, label: (v: FacetValue) => string) =>
      (values ?? []).map((v) => ({ value: v.value, label: label(v), count: v.count }));
    return [
      {
        key: 'connector',
        label: 'Connector',
        options: options(f?.connectors, (v) => CONNECTOR_LABELS[v.value as ConnectorId] ?? v.label),
      },
      { key: 'author', label: 'Author', options: options(f?.authors, (v) => v.label) },
    ];
  });

  protected readonly filterValues = computed(() => ({
    connector: [...this.filters().connectors],
    author: [...this.filters().authors],
  }));

  protected applyFilters({ values, search }: FilterDialogResult): void {
    this.state.set({
      q: search,
      connector: values['connector'] ?? [],
      author: values['author'] ?? [],
    });
  }

  protected clearFilters(): void {
    this.state.set({ q: '', connector: [], author: [] });
  }

  protected setSorting(sorting: SortingState): void {
    this.state.set({ sort: fromSorting(sorting, VIEW_SORT_FIELDS, DEFAULT_SORT) });
  }

  protected openView(id: string): void {
    void this.router.navigate(['/unified-views', id]);
  }
}
