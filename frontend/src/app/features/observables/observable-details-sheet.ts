import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideExternalLink } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmSheetImports } from '@spartan-ng/helm/sheet';
import { ASSET_TYPE_LABELS } from '../../data-access/assets-api';
import { OrgObservablesApi } from '../../data-access/org-observables-api';
import { OBSERVABLE_TYPE_LABELS, type ObservableType } from '../../mock/query-detail';
import { FP_REASON_LABELS } from '../../mock/false-positives';
import { CONNECTOR_LABELS } from '../../mock/query-tree';
import { timeAgo } from '../queries/format';

/** An Observable to show in the side panel: unique by type and value (ADR-0013). */
export interface ObservableRef {
  type: ObservableType;
  value: string;
}

/**
 * Side panel with one Observable's details across the Organization: when it was first seen and last observed, its
 * Connectors, links to its page on each enabled Connector's platform that has one (whichever Queries found it), and
 * which Queries found it (first / last seen and how often per Query, with links). Deleted Queries are
 * still listed, faded and without a link (docs/PRODUCT.md: Query); they do not count for the Observable. Shared by the
 * Observables overview, a Query's and a Unified view's Observables tab: the Observable (null = closed) in, it loads
 * the sightings itself (GET /observable-sightings), `closed` out.
 */
@Component({
  selector: 'app-observable-details-sheet',
  imports: [DatePipe, NgIcon, RouterLink, HlmBadgeImports, HlmButtonImports, HlmSheetImports],
  providers: [provideIcons({ lucideExternalLink })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-sheet side="right" [state]="observable() ? 'open' : 'closed'" (closed)="closed.emit()">
      <hlm-sheet-content *hlmSheetPortal class="w-full overflow-y-auto sm:max-w-md">
        @if (observable(); as i) {
          <hlm-sheet-header>
            <p class="text-muted-foreground text-xs">{{ typeLabels[i.type] }} Observable</p>
            <h3 hlmSheetTitle class="pe-8 font-mono text-base break-all">{{ i.value }}</h3>
            <p hlmSheetDescription>
              @if (details(); as d) {
                Found by {{ d.queries }} {{ d.queries === 1 ? 'Query' : 'Queries' }} · last observed
                {{ ago(d.lastSeen) }}
              } @else {
                <span class="sr-only">Loading</span>
              }
            </p>
          </hlm-sheet-header>

          <div class="space-y-6 px-4 pb-6">
            @if (sightings()?.falsePositive; as m) {
              <p class="bg-muted rounded-md px-3 py-2 text-sm" role="note">
                <strong class="font-medium">False positive for all Queries</strong> ·
                {{ reasonLabels[m.reason] }} · by {{ m.by.displayName }}, {{ m.at | date: 'MMM d' }}
                @if (m.note) {
                  <span class="text-muted-foreground block text-xs">{{ m.note }}</span>
                }
              </p>
            }
            @if (details(); as d) {
              <dl class="grid grid-cols-2 gap-3 text-sm">
                <div class="rounded-md border px-3 py-2">
                  <dt class="text-muted-foreground text-xs">First seen</dt>
                  <dd class="font-medium">{{ d.firstSeen | date: 'MMM d, y, HH:mm' }}</dd>
                </div>
                <div class="rounded-md border px-3 py-2">
                  <dt class="text-muted-foreground text-xs">Last observed</dt>
                  <dd class="font-medium">{{ d.lastSeen | date: 'MMM d, y, HH:mm' }}</dd>
                </div>
                @if (connectors().length) {
                  <div class="col-span-2 rounded-md border px-3 py-2">
                    <dt class="text-muted-foreground text-xs">Connectors</dt>
                    <dd class="mt-1 flex flex-wrap gap-1">
                      @for (c of connectors(); track c) {
                        <span hlmBadge variant="secondary">{{ connectorLabels[c] }}</span>
                      }
                    </dd>
                  </div>
                }
              </dl>
            }

            @if (sightings()?.platformLinks; as links) {
              @if (links.length) {
                <section aria-labelledby="observable-platforms-title" class="space-y-2">
                  <h4 id="observable-platforms-title" class="text-sm font-medium">Open in</h4>
                  <ul class="flex flex-wrap gap-2">
                    @for (l of links; track l.connector) {
                      <li>
                        <a
                          hlmBtn
                          variant="outline"
                          size="sm"
                          [href]="l.url"
                          target="_blank"
                          rel="noopener noreferrer"
                          data-platform-link
                        >
                          <ng-icon name="lucideExternalLink" aria-hidden="true" />{{
                            connectorLabels[l.connector]
                          }}<span class="sr-only"> (opens in a new tab)</span>
                        </a>
                      </li>
                    }
                  </ul>
                </section>
              }
            }

            @if (sightings()?.assets; as assets) {
              @if (assets.length) {
                <section aria-labelledby="observable-assets-title" class="space-y-2">
                  <h4 id="observable-assets-title" class="text-sm font-medium">Matching Assets</h4>
                  <ul class="divide-y rounded-md border">
                    @for (a of assets; track a.id) {
                      <li class="space-y-1 px-3 py-2.5" data-matching-asset>
                        <div class="flex flex-wrap items-center gap-2">
                          <span class="font-mono text-xs break-all">{{ a.value }}</span>
                          <span hlmBadge variant="outline">{{ assetTypeLabels[a.type] }}</span>
                          @if (a.silenced) {
                            <span
                              hlmBadge
                              variant="outline"
                              class="text-muted-foreground font-normal"
                              title="Still matches, but causes no Asset hit Alerts"
                              >Silenced</span
                            >
                          }
                        </div>
                        <p class="text-muted-foreground text-xs">{{ a.organization }}</p>
                      </li>
                    }
                  </ul>
                </section>
              }
            }

            <section aria-labelledby="observable-queries-title" class="space-y-2">
              <h4 id="observable-queries-title" class="text-sm font-medium">Found by Queries</h4>
              @if (failed()) {
                <p role="alert" class="text-destructive text-sm">
                  The Queries could not be loaded.
                </p>
              } @else if (sightings(); as s) {
                <ul class="divide-y rounded-md border">
                  @for (q of s.queries; track q.id) {
                    <li
                      class="space-y-1 px-3 py-2.5"
                      [class.opacity-60]="q.deleted"
                      [attr.data-deleted]="q.deleted ? '' : null"
                    >
                      <div class="flex items-center gap-2">
                        <span hlmBadge variant="outline" class="shrink-0">{{
                          connectorLabels[q.connector]
                        }}</span>
                        @if (q.deleted) {
                          <span
                            class="text-muted-foreground truncate text-sm font-medium line-through"
                            >{{ q.name }}</span
                          >
                          <span hlmBadge variant="secondary" class="shrink-0 font-normal"
                            >Deleted</span
                          >
                        } @else {
                          <a
                            [routerLink]="['/queries', q.id]"
                            class="truncate text-sm font-medium underline-offset-4 hover:underline"
                            >{{ q.name }}</a
                          >
                        }
                      </div>
                      @if (q.falsePositive; as m) {
                        <p class="text-xs">
                          <span hlmBadge variant="outline" class="text-muted-foreground font-normal"
                            >False positive</span
                          >
                          <span class="text-muted-foreground ms-1"
                            >{{ reasonLabels[m.reason] }} · by {{ m.by.displayName }}</span
                          >
                        </p>
                      }
                      <p class="text-muted-foreground text-xs">
                        First {{ q.firstSeen | date: 'MMM d' }} · last
                        {{ q.lastSeen | date: 'MMM d, HH:mm' }} · seen in {{ q.timesSeen }}
                        {{ q.timesSeen === 1 ? 'Run' : 'Runs' }}
                      </p>
                    </li>
                  }
                </ul>
              } @else {
                <p class="text-muted-foreground text-sm" aria-live="polite">Loading the Queries…</p>
              }
            </section>
          </div>
        }
      </hlm-sheet-content>
    </hlm-sheet>
  `,
})
export class ObservableDetailsSheet {
  private readonly api = inject(OrgObservablesApi);

  readonly observable = input<ObservableRef | null>(null);
  readonly closed = output<void>();

  /** The selected Observable's sightings: where in the Organization it was seen. */
  private readonly resource = rxResource({
    params: () => {
      const o = this.observable();
      return o ? { type: o.type, value: o.value } : undefined;
    },
    stream: ({ params }) => this.api.sightings(params.type, params.value),
  });
  /** The sightings once loaded (undefined while loading or failed). */
  protected readonly sightings = computed(() =>
    this.resource.hasValue() ? this.resource.value() : undefined,
  );
  protected readonly failed = computed(() => !!this.resource.error());
  /** Organization-wide first / last seen and how many (not deleted) Queries found it. */
  protected readonly details = computed(() => {
    const s = this.sightings();
    return s
      ? {
          firstSeen: new Date(s.firstSeen),
          lastSeen: new Date(s.lastSeen),
          queries: s.queries.filter((q) => !q.deleted).length,
        }
      : undefined;
  });

  protected readonly typeLabels = OBSERVABLE_TYPE_LABELS;
  protected readonly connectorLabels = CONNECTOR_LABELS;
  protected readonly assetTypeLabels = ASSET_TYPE_LABELS;
  protected readonly reasonLabels = FP_REASON_LABELS;
  protected readonly connectors = computed(() => [
    ...new Set((this.sightings()?.queries ?? []).filter((q) => !q.deleted).map((q) => q.connector)),
  ]);

  protected ago(date: Date): string {
    return timeAgo(date, new Date());
  }
}
