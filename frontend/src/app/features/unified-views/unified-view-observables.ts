import { LiveViewObservables } from './live-view-observables';
import { UnifiedViewContext } from './unified-view-context';
import { DatePipe, DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideX } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import { HlmTooltipImports } from '@spartan-ng/helm/tooltip';
import {
  allFalsePositiveMarks,
  applyFpFilter,
  type FpFilter,
  fpFilterOf,
  isFalsePositiveForAll,
} from '../../mock/false-positives';
import { observableKey } from '../../mock/org-observables';
import { type FacetOption, FacetFilter } from 'ui';
import { OBSERVABLE_TYPE_LABELS, type ObservableType } from '../../mock/query-detail';
import { CONNECTOR_LABELS } from '../../mock/query-tree';
import { getMockUnifiedViewDetail, type UnifiedObservable } from '../../mock/unified-view';

type FoundBy = 'one' | 'several' | 'all';
type FilterKey = 'type' | 'connector' | 'found';

const list = (param: string | undefined): string[] =>
  param ? param.split(',').filter(Boolean) : [];

/** How many members found an Observable: only one, several (not all), or all of them. */
export function foundBy(observable: UnifiedObservable, memberCount: number): FoundBy {
  const n = observable.queryIds.length;
  return n <= 1 ? 'one' : n >= memberCount ? 'all' : 'several';
}

/**
 * Unified view Observables tab: the de-duplicated Observable list with which Connectors found each Observable and which
 * member saw it first. Filters (Type, Connector, Found by, False positives) live in the URL. False positives
 * are marked on the member Queries; here they are only shown (muted, hidden by default).
 */
@Component({
  selector: 'app-unified-view-observables',
  imports: [
    LiveViewObservables,
    DatePipe,
    DecimalPipe,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmTableImports,
    HlmToggleGroupImports,
    HlmTooltipImports,
    FacetFilter,
  ],
  providers: [provideIcons({ lucideX })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (!ctx.isMock()) {
      <app-live-view-observables />
    } @else {
      @if (detail(); as d) {
        <section hlmCard aria-labelledby="view-observables-title">
          <div
            hlmCardHeader
            class="flex flex-col gap-4 xl:flex-row xl:items-start xl:justify-between"
          >
            <div class="space-y-1.5">
              <h3 hlmCardTitle id="view-observables-title">Distinct Observables</h3>
              <p hlmCardDescription aria-live="polite">
                @if (hasFilters() || fpFilter() !== 'include') {
                  {{ rows().length | number }} of {{ d.observables.length | number }} Observables
                  match
                } @else {
                  {{ d.observables.length | number }} Observables, each shown once with the
                  Connectors that found it
                }
                @if (hiddenFp(); as hidden) {
                  · {{ hidden }} false {{ hidden === 1 ? 'positive' : 'positives' }} hidden
                }
              </p>
            </div>
            <div
              role="search"
              aria-label="Filter Observables"
              class="flex flex-wrap items-center gap-2"
            >
              <ui-facet-filter
                label="Type"
                [options]="typeOptions()"
                [selected]="filters().types"
                (selectedChange)="setFilter('type', $event)"
              />
              <ui-facet-filter
                label="Connector"
                [options]="connectorOptions()"
                [selected]="filters().connectors"
                (selectedChange)="setFilter('connector', $event)"
              />
              <ui-facet-filter
                label="Found by"
                [options]="foundOptions()"
                [selected]="filters().found"
                (selectedChange)="setFilter('found', $event)"
              />
              <hlm-toggle-group
                type="single"
                variant="outline"
                size="sm"
                aria-label="False positives"
                [value]="fpFilter()"
                (valueChange)="setFp($event)"
              >
                <button hlmToggleGroupItem value="hide">Hide false positives</button>
                <button hlmToggleGroupItem value="include">Include</button>
                <button hlmToggleGroupItem value="only">Only</button>
              </hlm-toggle-group>
              @if (hasFilters()) {
                <button hlmBtn variant="ghost" size="sm" type="button" (click)="clearFilters()">
                  <ng-icon name="lucideX" aria-hidden="true" />Clear filters
                </button>
              }
            </div>
          </div>
          <div hlmCardContent>
            <div hlmTableContainer>
              <table hlmTable>
                <caption class="sr-only">
                  Distinct Observables, most recently seen first
                </caption>
                <thead hlmTHead>
                  <tr hlmTr>
                    <th hlmTh scope="col">Observable</th>
                    <th hlmTh scope="col">Type</th>
                    <th hlmTh scope="col">Found by</th>
                    <th hlmTh scope="col">First found by</th>
                    <th hlmTh scope="col">First seen</th>
                    <th hlmTh scope="col">Last seen</th>
                  </tr>
                </thead>
                <tbody hlmTBody>
                  @for (observable of rows(); track observable.type + observable.value) {
                    @let fp = isFp(observable);
                    <tr
                      hlmTr
                      [class.text-muted-foreground]="fp"
                      [attr.data-false-positive]="fp ? 'true' : null"
                    >
                      <td hlmTd class="max-w-md">
                        <div class="flex min-w-0 items-center gap-2">
                          <span
                            class="block max-w-64 truncate font-mono text-xs"
                            [class.line-through]="fp"
                            [title]="observable.value"
                            >{{ observable.value }}</span
                          >
                          @if (fp) {
                            <button
                              type="button"
                              hlmBadge
                              variant="outline"
                              class="text-muted-foreground shrink-0 cursor-help font-normal"
                              [hlmTooltip]="fpText(observable)"
                              [attr.aria-label]="'False positive. ' + fpText(observable)"
                            >
                              False positive
                            </button>
                          }
                        </div>
                      </td>
                      <td hlmTd>
                        <span hlmBadge variant="outline">{{ typeLabels[observable.type] }}</span>
                      </td>
                      <td hlmTd>
                        <ul
                          class="flex flex-wrap gap-1"
                          [attr.aria-label]="'Found by ' + queryNames(observable.queryIds)"
                          [title]="queryNames(observable.queryIds)"
                        >
                          @for (c of observable.connectors; track c) {
                            <li>
                              <span hlmBadge variant="secondary">{{ connectorLabels[c] }}</span>
                            </li>
                          }
                          @if (observable.queryIds.length > observable.connectors.length) {
                            <li class="text-muted-foreground text-xs">
                              {{ observable.queryIds.length }} Queries
                            </li>
                          }
                        </ul>
                      </td>
                      <td
                        hlmTd
                        class="max-w-56 truncate text-sm"
                        [title]="queryNames([observable.firstFoundBy])"
                      >
                        {{ queryNames([observable.firstFoundBy]) }}
                      </td>
                      <td hlmTd class="whitespace-nowrap">
                        {{ observable.firstSeen | date: 'MMM d, HH:mm' }}
                      </td>
                      <td hlmTd class="whitespace-nowrap">
                        {{ observable.lastSeen | date: 'MMM d, HH:mm' }}
                      </td>
                    </tr>
                  } @empty {
                    <tr hlmTr>
                      <td hlmTd colspan="6" class="text-muted-foreground h-24 text-center">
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
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
          </div>
        </section>
      }
    }
  `,
})
export class UnifiedViewObservables {
  protected readonly ctx = inject(UnifiedViewContext);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);

  /** Parent route param + own query params (comma-separated). */
  readonly viewId = input('');
  readonly type = input<string>();
  readonly connector = input<string>();
  readonly found = input<string>();
  /** False positives: `include` or `only` (default: hide). */
  readonly fp = input<string>();

  protected readonly detail = computed(() => getMockUnifiedViewDetail(this.viewId()));

  protected readonly filters = computed(() => ({
    types: list(this.type()),
    connectors: list(this.connector()),
    found: list(this.found()),
  }));

  protected readonly hasFilters = computed(() =>
    Object.values(this.filters()).some((v) => v.length > 0),
  );

  protected readonly fpFilter = computed<FpFilter>(() => fpFilterOf(this.fp()));

  /** In a view, an Observable is a false positive when marked for the Organization or by every member that found it. */
  protected isFp(observable: UnifiedObservable): boolean {
    return isFalsePositiveForAll(
      observableKey(observable.type, observable.value),
      observable.queryIds,
    );
  }

  protected fpText(observable: UnifiedObservable): string {
    const key = observableKey(observable.type, observable.value);
    return allFalsePositiveMarks().some((m) => m.key === key && m.scope === 'org')
      ? 'Marked for all Queries'
      : `Marked by ${observable.queryIds.length === 1 ? 'the member Query' : `all ${observable.queryIds.length} member Queries`} that found it`;
  }

  protected readonly rows = computed(() =>
    applyFpFilter(this.filtered(), this.fpFilter(), (i) => this.isFp(i)),
  );
  protected readonly hiddenFp = computed(() =>
    this.fpFilter() === 'hide' ? this.filtered().filter((i) => this.isFp(i)).length : 0,
  );

  private readonly filtered = computed(() => {
    const d = this.detail();
    if (!d) return [];
    const f = this.filters();
    return d.observables.filter(
      (observable) =>
        (!f.types.length || f.types.includes(observable.type)) &&
        (!f.connectors.length || observable.connectors.some((c) => f.connectors.includes(c))) &&
        (!f.found.length || f.found.includes(foundBy(observable, d.queries.length))),
    );
  });

  protected readonly typeOptions = computed<FacetOption[]>(() => {
    const observables = this.detail()?.observables ?? [];
    return (Object.keys(OBSERVABLE_TYPE_LABELS) as ObservableType[])
      .map((t) => ({
        value: t,
        label: OBSERVABLE_TYPE_LABELS[t],
        count: observables.filter((i) => i.type === t).length,
      }))
      .filter((o) => o.count > 0);
  });

  protected readonly connectorOptions = computed<FacetOption[]>(() => {
    const d = this.detail();
    const connectors = [...new Set((d?.queries ?? []).map((q) => q.connector))];
    return connectors.map((c) => ({
      value: c,
      label: CONNECTOR_LABELS[c],
      count: (d?.observables ?? []).filter((i) => i.connectors.includes(c)).length,
    }));
  });

  protected readonly foundOptions = computed<FacetOption[]>(() => {
    const d = this.detail();
    const n = d?.queries.length ?? 0;
    const count = (f: FoundBy) => (d?.observables ?? []).filter((i) => foundBy(i, n) === f).length;
    const options: FacetOption[] = [
      { value: 'all', label: `All ${n} Queries`, count: count('all') },
      { value: 'several', label: 'Several Queries', count: count('several') },
      { value: 'one', label: 'Only one Query', count: count('one') },
    ];
    // With two members, "several" (more than one but not all) cannot happen.
    return options.filter((o) => o.value !== 'several' || n > 2);
  });

  private readonly queryNameById = computed(
    () =>
      new Map(
        (this.detail()?.queries ?? []).map((q) => [
          q.id,
          `${q.name} (${CONNECTOR_LABELS[q.connector]})`,
        ]),
      ),
  );

  protected queryNames(ids: readonly string[]): string {
    return ids.map((id) => this.queryNameById().get(id) ?? id).join(', ');
  }

  protected setFilter(key: FilterKey, values: readonly string[]): void {
    this.updateParams({ [key]: values.length ? values.join(',') : null });
  }

  protected clearFilters(): void {
    this.updateParams({ type: null, connector: null, found: null, fp: null });
  }

  protected setFp(value: unknown): void {
    if (value === 'hide' || value === 'include' || value === 'only') {
      this.updateParams({ fp: value === 'hide' ? null : value });
    }
  }

  private updateParams(queryParams: Record<string, string | null>): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams,
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
  }

  protected readonly typeLabels = OBSERVABLE_TYPE_LABELS;
  protected readonly connectorLabels = CONNECTOR_LABELS;
}
