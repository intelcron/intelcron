import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideChevronLeft, lucideChevronRight } from '@ng-icons/lucide';
import { RouterLink } from '@angular/router';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { ExportButton } from 'ui';
import {
  type AssetMatchScope,
  AssetMatchesApi,
  type ObservableAssetMatch,
} from '../../data-access/asset-matches-api';
import { ASSET_TYPE_LABELS } from '../../data-access/assets-api';
import { downloadCsv } from '../../data-access/csv-file';
import { OBSERVABLE_TYPE_LABELS } from '../../mock/query-detail';
import { ObservableDetailsSheet, type ObservableRef } from '../observables/observable-details-sheet';
import { injectUrlState, pageParam } from '../../routing/url-state';

/** Rows per page of an Assets tab. */
export const ASSET_MATCHES_PAGE_SIZE = 50;

/** An Asset's value as shown: an IP range as "start - end". */
export function assetValueLabel(type: string, value: string): string {
  return type === 'ip-range' ? value.replace('-', ' - ') : value;
}

/**
 * Assets tab of a Query or Unified view: one row per Observable and the Asset it matches (organization, Asset,
 * Observable), the Tracked Observable types (for a view: those a member that found the Observable tracks), without
 * False positives, silenced Assets included, and a CSV export of all
 * rows. A row opens its Observable in the side panel, as on the Observables tab. The page number lives in the URL.
 */
@Component({
  selector: 'app-asset-matches-tab',
  imports: [
    DecimalPipe,
    ExportButton,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmTableImports,
    NgIcon,
    ObservableDetailsSheet,
    RouterLink,
  ],
  providers: [provideIcons({ lucideChevronLeft, lucideChevronRight })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section hlmCard aria-labelledby="asset-matches-title">
      <div hlmCardHeader class="flex flex-wrap items-start justify-between gap-3">
        <div class="space-y-1.5">
          <h3 hlmCardTitle id="asset-matches-title">Matching Assets</h3>
          <p hlmCardDescription>
            The Assets of the Organization that {{ subject() }} Observables of a Tracked Observable
            type match, without False positives.
            @if (page(); as p) {
              {{ p.total | number }} {{ p.total === 1 ? 'match' : 'matches' }}.
            }
          </p>
        </div>
        <ui-export-button
          hint="Every match on this tab: organization, Asset and Observable (at most 100,000 rows)"
          [busy]="exporting()"
          [disabled]="!page()?.total"
          (export)="exportCsv()"
        />
      </div>
      <div hlmCardContent>
        @if (list.error()) {
          <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
            <p>The matching Assets could not be loaded.</p>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="list.reload()">
              Try again
            </button>
          </div>
        } @else if (page(); as p) {
          @if (!p.assets) {
            <p class="text-muted-foreground text-sm" data-empty>
              The Organization has no Assets yet.
              <a routerLink="/assets" class="underline underline-offset-4">Add Assets</a>
              to see which Observables match them.
            </p>
          } @else if (!p.total) {
            <p class="text-muted-foreground text-sm" data-empty>
              No Observable of this {{ noun() }} matches an Asset.
            </p>
          } @else {
            <div hlmTableContainer>
              <table hlmTable>
                <caption class="sr-only">
                  Matching Assets
                </caption>
                <thead hlmTHead>
                  <tr hlmTr>
                    <th hlmTh scope="col">Organization</th>
                    <th hlmTh scope="col">Asset</th>
                    <th hlmTh scope="col">Observable</th>
                  </tr>
                </thead>
                <tbody hlmTBody>
                  @for (m of p.items; track $index) {
                    <tr
                      hlmTr
                      data-match
                      class="cursor-pointer"
                      [class.bg-muted]="isOpened(m)"
                      (click)="open(m)"
                    >
                      <td hlmTd>{{ m.asset.organization }}</td>
                      <td hlmTd>
                        <div class="flex min-w-0 flex-wrap items-center gap-2">
                          <span class="font-mono text-xs">{{ assetValue(m) }}</span>
                          <span hlmBadge variant="outline">{{ assetTypes[m.asset.type] }}</span>
                          @if (m.asset.silenced) {
                            <span
                              hlmBadge
                              variant="outline"
                              class="text-muted-foreground font-normal"
                              title="Matches, but raises no Asset hit Alerts"
                              >Silenced</span
                            >
                          }
                        </div>
                      </td>
                      <td hlmTd class="max-w-md">
                        <div class="flex min-w-0 flex-wrap items-center gap-2">
                          <button
                            type="button"
                            class="block max-w-96 truncate text-left font-mono text-xs underline-offset-4 hover:underline"
                            [title]="m.observableValue"
                            [attr.aria-label]="'Show details of ' + m.observableValue"
                            (click)="$event.stopPropagation(); open(m)"
                          >
                            {{ m.observableValue }}
                          </button>
                          <span hlmBadge variant="outline">{{
                            observableTypes[m.observableType]
                          }}</span>
                        </div>
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
            @if (p.total > pageSize) {
              <nav
                class="flex flex-wrap items-center justify-between gap-3 pt-4 text-sm"
                aria-label="Matching Asset pages"
              >
                <p class="text-muted-foreground tabular-nums" aria-live="polite">
                  {{ (p.page - 1) * pageSize + 1 | number }}–{{
                    (p.page - 1) * pageSize + p.items.length | number
                  }}
                  of {{ p.total | number }}
                </p>
                <div class="flex items-center gap-2">
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    [disabled]="p.page <= 1"
                    (click)="state.set({ page: p.page - 1 })"
                  >
                    <ng-icon name="lucideChevronLeft" aria-hidden="true" />Previous
                  </button>
                  <span class="tabular-nums">Page {{ p.page }} of {{ pages() }}</span>
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    [disabled]="p.page >= pages()"
                    (click)="state.set({ page: p.page + 1 })"
                  >
                    Next<ng-icon name="lucideChevronRight" aria-hidden="true" />
                  </button>
                </div>
              </nav>
            }
          }
        } @else {
          <p class="text-muted-foreground text-sm" aria-live="polite">Loading…</p>
        }
      </div>
    </section>
    <app-observable-details-sheet [observable]="opened()" (closed)="opened.set(null)" />
  `,
})
export class AssetMatchesTab {
  /** A Query's or a Unified view's tab. */
  readonly scope = input.required<AssetMatchScope>();
  /** The Query's or Unified view's id. */
  readonly id = input.required<string>();

  private readonly api = inject(AssetMatchesApi);
  protected readonly state = injectUrlState({ page: pageParam() });
  protected readonly pageSize = ASSET_MATCHES_PAGE_SIZE;
  protected readonly assetTypes = ASSET_TYPE_LABELS as Record<string, string>;
  protected readonly observableTypes = OBSERVABLE_TYPE_LABELS as Record<string, string>;
  protected readonly exporting = signal(false);
  /** The Observable shown in the side panel; null while it is closed. */
  protected readonly opened = signal<ObservableRef | null>(null);

  protected readonly noun = computed(() => (this.scope() === 'query' ? 'Query' : 'Unified view'));
  protected readonly subject = computed(() =>
    this.scope() === 'query' ? "this Query's" : "this Unified view's member Queries'",
  );

  protected readonly list = rxResource({
    params: () =>
      this.id() ? { scope: this.scope(), id: this.id(), page: this.state.page() } : undefined,
    stream: ({ params }) => this.api.list(params.scope, params.id, params.page, this.pageSize),
  });
  /** The latest page; kept while the next one loads. */
  protected readonly page = computed(() => (this.list.hasValue() ? this.list.value() : undefined));
  protected readonly pages = computed(() =>
    Math.max(1, Math.ceil((this.page()?.total ?? 0) / this.pageSize)),
  );

  protected assetValue(m: ObservableAssetMatch): string {
    return assetValueLabel(m.asset.type, m.asset.value);
  }

  protected open(m: ObservableAssetMatch): void {
    this.opened.set({ type: m.observableType, value: m.observableValue });
  }

  protected isOpened(m: ObservableAssetMatch): boolean {
    const o = this.opened();
    return !!o && o.type === m.observableType && o.value === m.observableValue;
  }

  /** Downloads every match as CSV. */
  protected exportCsv(): Promise<void> {
    return downloadCsv(this.exporting, () => this.api.exportCsv(this.scope(), this.id()));
  }
}
