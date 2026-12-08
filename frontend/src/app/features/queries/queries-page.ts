import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucidePlus } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { rxResource } from '@angular/core/rxjs-interop';
import { type FacetOption, FilterDialog, type FilterDialogResult, type FilterField } from 'ui';
import { AuthService } from '../../data-access/auth';
import { QueriesApi } from '../../data-access/queries-api';
import type { FacetValue } from '../../api/generated/models/facet-value';
import { CONNECTOR_LABELS, type ConnectorId } from '../../mock/query-tree';
import { QueriesTable } from './queries-table';
import { toQueryRow } from './query-rows';

/** Up to this many Queries are shown (sorted in the table); paging comes when instances grow past it. */
const PAGE_SIZE = 200;

/** Splits a comma-separated query param into values. */
const list = (param: string | undefined): string[] =>
  param ? param.split(',').filter(Boolean) : [];

/**
 * Queries overview: all Queries in the Organization in one sortable table. Top right: a Filters
 * button (dialog with search, Connector, Author, Label, Status) and New Query. Filters live in the
 * URL (?connector=…), so a filtered view can be shared and survives going back from a Query page.
 */
@Component({
  selector: 'app-queries-page',
  imports: [RouterLink, NgIcon, HlmButtonImports, HlmCardImports, FilterDialog, QueriesTable],
  providers: [provideIcons({ lucidePlus })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section hlmCard class="mx-auto max-w-7xl" aria-labelledby="queries-title">
      <div hlmCardHeader class="flex flex-row flex-wrap items-start justify-between gap-4">
        <div class="space-y-1.5">
          <h2 hlmCardTitle id="queries-title">All Queries</h2>
          <p hlmCardDescription aria-live="polite">
            @if (list.isLoading() && !data()) {
              Loading Queries…
            } @else if (hasFilters()) {
              {{ total() }} of {{ allCount() }} Queries
            } @else {
              {{ total() }} {{ total() === 1 ? 'Query' : 'Queries' }}
            }
          </p>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <ui-filter-dialog
            title="Filter Queries"
            searchPlaceholder="Name, query string or Label…"
            [searchEnabled]="true"
            [fields]="filterFields()"
            [values]="filterValues()"
            [search]="q() ?? ''"
            (applied)="applyFilters($event)"
          />
          @if (canCreate()) {
            <a hlmBtn size="sm" routerLink="/queries/new"
              ><ng-icon name="lucidePlus" aria-hidden="true" />New Query</a
            >
          }
        </div>
      </div>

      <div hlmCardContent>
        @if (list.error()) {
          <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
            <p>The Queries could not be loaded.</p>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="list.reload()">
              Try again
            </button>
          </div>
        } @else {
          <app-queries-table [rows]="rows()" (open)="openQuery($event)">
            <span empty>
              @if (hasFilters()) {
                No Queries match these filters.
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
              } @else if (!list.isLoading()) {
                No Queries yet.
                @if (canCreate()) {
                  <a routerLink="/queries/new" class="underline underline-offset-4"
                    >Create the first one</a
                  >.
                }
              }
            </span>
          </app-queries-table>
          @if (total() > rows().length) {
            <p class="text-muted-foreground mt-3 text-xs">
              Showing the newest {{ rows().length }} of {{ total() }}; filter to narrow down.
            </p>
          }
        }
      </div>
    </section>
  `,
})
export class QueriesPage {
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  protected readonly canCreate = inject(AuthService).canCreate;
  private readonly api = inject(QueriesApi);

  /** Query params (withComponentInputBinding): comma-separated values. */
  readonly q = input<string>();
  readonly connector = input<string>();
  readonly author = input<string>();
  readonly label = input<string>();
  readonly status = input<string>();

  /** GET /api/v1/queries with the filters from the URL (the server filters; the table sorts). */
  protected readonly list = rxResource({
    params: () => ({
      q: this.q() || undefined,
      connector: this.connector() || undefined,
      author: this.author() || undefined,
      label: this.label() || undefined,
      status: this.status() || undefined,
      pageSize: PAGE_SIZE,
    }),
    stream: ({ params }) => this.api.list(params),
  });
  private readonly data = computed(() => (this.list.hasValue() ? this.list.value() : undefined));
  protected readonly rows = computed(() => (this.data()?.items ?? []).map(toQueryRow));
  protected readonly total = computed(() => this.data()?.total ?? 0);
  /** All Queries in the Organization (the status facet counts every Query once). */
  protected readonly allCount = computed(() =>
    (this.data()?.facets.statuses ?? []).reduce((n, f) => n + f.count, 0),
  );
  protected readonly hasFilters = computed(
    () =>
      !!(this.q()?.trim() || this.connector() || this.author() || this.label() || this.status()),
  );

  private readonly facet = (
    values: readonly FacetValue[] | undefined,
    label: (v: FacetValue) => string = (v) => v.label,
  ): FacetOption[] =>
    (values ?? []).map((v) => ({ value: v.value, label: label(v), count: v.count }));
  protected readonly filterFields = computed<FilterField[]>(() => {
    const f = this.data()?.facets;
    return [
      {
        key: 'connector',
        label: 'Connector',
        options: this.facet(
          f?.connectors,
          (v) => CONNECTOR_LABELS[v.value as ConnectorId] ?? v.value,
        ),
      },
      { key: 'author', label: 'Author', options: this.facet(f?.authors) },
      { key: 'label', label: 'Label', options: this.facet(f?.labels) },
      {
        key: 'status',
        label: 'Status',
        options: this.facet(f?.statuses, (v) => (v.value === 'active' ? 'Active' : 'Paused')),
      },
    ];
  });
  protected readonly filterValues = computed(() => ({
    connector: list(this.connector()),
    author: list(this.author()),
    label: list(this.label()),
    status: list(this.status()),
  }));

  protected applyFilters({ values, search }: FilterDialogResult): void {
    const param = (key: string) => (values[key]?.length ? values[key].join(',') : null);
    this.updateParams({
      q: search || null,
      connector: param('connector'),
      author: param('author'),
      label: param('label'),
      status: param('status'),
    });
  }

  protected clearFilters(): void {
    this.updateParams({ q: null, connector: null, author: null, label: null, status: null });
  }

  protected openQuery(id: string): void {
    void this.router.navigate(['/queries', id]);
  }

  private updateParams(queryParams: Record<string, string | null>): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams,
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }
}
