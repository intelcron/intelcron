import { LiveViewOverview } from './live-view-overview';
import { UnifiedViewContext } from './unified-view-context';
import { DatePipe, DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { isFalsePositiveForAll } from '../../mock/false-positives';
import { observableKey } from '../../mock/org-observables';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideArrowRight } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import {
  type ChartMarker,
  DEFAULT_DATE_RANGE_PRESETS,
  type DateRange,
  presetRange,
  StatImports,
} from 'ui';
import { getMockQueryDetail, OBSERVABLE_TYPE_LABELS, MOCK_NOW } from '../../mock/query-detail';
import { EVENT_CATEGORY_LABELS, type MockEvent, MockEventStore } from '../../mock/query-events';
import { CONNECTOR_LABELS } from '../../mock/query-tree';
import {
  contributions,
  getMockUnifiedViewDetail,
  newObservablesSince,
  overlapPct,
  viewTrackedTypes,
  viewTrend,
  type ViewTrendPoint,
} from '../../mock/unified-view';
import { typeList } from '../../mock/tracked-types';
import { timeAgo } from '../queries/format';
import { ContributionBars } from './contribution-bars';
import { type TrendChart, TrendCharts } from '../queries/trend-charts';

const DAY = 86_400_000;

/** An Event of one or more member Queries, de-duplicated by name + date. */
interface ViewEvent {
  event: MockEvent;
  number: number;
  queryNames: string[];
  /** Change in average distinct Observables per day, 7 days before vs after; null if not enough data. */
  changePct: number | null;
  inRange: boolean;
}

function distinctChange(trend: readonly ViewTrendPoint[], at: Date): number | null {
  const t = at.getTime();
  const avg = (from: number, to: number) => {
    const days = trend.filter((p) => p.day >= from && p.day < to);
    return days.length ? days.reduce((n, p) => n + p.distinct, 0) / days.length : null;
  };
  const before = avg(t - 7 * DAY, t);
  const after = avg(t, t + 7 * DAY);
  return before && after !== null ? Math.round(((after - before) / before) * 100) : null;
}

/**
 * Unified view Overview: key numbers, who found what (per member), charts of distinct and new Observables
 * with the member Queries' Events (read-only), and the member Queries in brief.
 */
@Component({
  selector: 'app-unified-view-overview',
  imports: [
    LiveViewOverview,
    DatePipe,
    DecimalPipe,
    RouterLink,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    StatImports,
    TrendCharts,
    ContributionBars,
  ],
  providers: [provideIcons({ lucideArrowRight })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (!ctx.isMock()) {
      <app-live-view-overview />
    } @else {
      @if (detail(); as d) {
        <div class="space-y-6">
          <ui-stats label="Key numbers">
            <ui-stat label="Distinct Observables" [value]="d.observables.length | number"
              >across {{ d.queries.length }} Queries</ui-stat
            >
            <ui-stat label="Overlap" [value]="overlap() + '%'"
              >found by more than one Query</ui-stat
            >
            <ui-stat
              label="New Observables (7 days)"
              [value]="'+' + (new7d() | number)"
              [tone]="new7d() > 0 ? 'success' : 'default'"
            >
              {{ trackedText() }}
            </ui-stat>
            <ui-stat
              label="Open alerts"
              [value]="openAlerts()"
              [tone]="openAlerts() > 0 ? 'warning' : 'default'"
            >
              <a routerLink="../alerts" class="text-foreground underline-offset-4 hover:underline"
                >View alerts</a
              >
            </ui-stat>
          </ui-stats>

          <div class="grid gap-6 lg:grid-cols-3">
            <section hlmCard class="min-w-0 lg:col-span-2" aria-labelledby="view-trend-title">
              <div hlmCardHeader>
                <h3 hlmCardTitle id="view-trend-title">Observables</h3>
                <p hlmCardDescription>
                  Distinct and new Observables per day across all member Queries, with their Events
                </p>
                <p class="text-muted-foreground text-sm">
                  New Observables count:
                  <strong class="text-foreground font-medium">{{ trackedText() }}</strong> (the
                  member Queries' tracked types combined)
                  @if (fpCount(); as fp) {
                    ·
                    <a
                      routerLink="../observables"
                      [queryParams]="{ fp: 'only' }"
                      class="underline-offset-4 hover:underline"
                    >
                      {{ fp }} false {{ fp === 1 ? 'positive' : 'positives' }} left out
                    </a>
                  }
                </p>
              </div>
              <div hlmCardContent>
                <app-trend-charts
                  [(range)]="range"
                  [now]="now"
                  [charts]="charts()"
                  [markers]="chartMarkers()"
                >
                  @if (events().length) {
                    <section aria-labelledby="view-events-title" class="space-y-2">
                      <h4 id="view-events-title" class="text-sm font-medium">
                        Events from member Queries
                      </h4>
                      <ul class="divide-y rounded-md border">
                        @for (e of events(); track e.event.id) {
                          <li
                            class="flex flex-col gap-1 px-3 py-2.5 sm:flex-row sm:items-center sm:gap-4"
                          >
                            <div class="min-w-0 flex-1 space-y-1">
                              <div class="flex flex-wrap items-center gap-2">
                                <span
                                  class="bg-foreground text-background inline-flex h-5 min-w-5 items-center justify-center rounded-full px-1.5 text-[10px] font-semibold"
                                  aria-hidden="true"
                                  >{{ e.number }}</span
                                >
                                <span class="sr-only">Marker {{ e.number }}:</span>
                                <span hlmBadge variant="outline">{{
                                  categoryLabels[e.event.category]
                                }}</span>
                                <span class="text-sm font-medium">{{ e.event.name }}</span>
                              </div>
                              <p class="text-muted-foreground text-xs">
                                {{ e.event.date | date: 'mediumDate' }} · from
                                {{ e.queryNames.join(', ') }}
                                @if (!e.inRange) {
                                  · outside the selected range
                                }
                              </p>
                            </div>
                            <p class="shrink-0 text-sm tabular-nums">
                              @if (e.changePct !== null) {
                                <strong
                                  >{{ e.changePct > 0 ? '+' : e.changePct < 0 ? '−' : ''
                                  }}{{ abs(e.changePct) }}%</strong
                                >
                                <span class="text-muted-foreground">
                                  distinct Observables after (7 days)</span
                                >
                              } @else {
                                <span class="text-muted-foreground">Too early to compare</span>
                              }
                            </p>
                          </li>
                        }
                      </ul>
                      <p class="text-muted-foreground text-xs">
                        Events are added on a Query's Overview.
                      </p>
                    </section>
                  }
                </app-trend-charts>
              </div>
            </section>

            <section hlmCard aria-labelledby="who-title">
              <div hlmCardHeader>
                <h3 hlmCardTitle id="who-title">Who found what</h3>
                <p hlmCardDescription>What each Query adds, and where they confirm each other</p>
              </div>
              <div hlmCardContent>
                <app-contribution-bars [items]="contributions()" />
              </div>
            </section>
          </div>

          <section hlmCard aria-labelledby="members-title">
            <div hlmCardHeader>
              <h3 hlmCardTitle id="members-title">Member Queries</h3>
              <p hlmCardDescription>
                {{ d.queries.length }} Queries; paused Queries stay in, but their Observables no
                longer update
              </p>
            </div>
            <div hlmCardContent>
              <ul class="divide-y">
                @for (m of members(); track m.id) {
                  <li
                    class="flex flex-wrap items-center gap-x-3 gap-y-1 py-2.5 first:pt-0 last:pb-0"
                  >
                    <span hlmBadge variant="outline">{{ connectorLabels[m.connector] }}</span>
                    <a
                      [routerLink]="['/queries', m.id]"
                      class="min-w-0 flex-1 truncate text-sm font-medium underline-offset-4 hover:underline"
                    >
                      {{ m.name }}
                    </a>
                    @if (m.status === 'paused') {
                      <span hlmBadge variant="outline" class="text-warning border-warning/40"
                        >Paused</span
                      >
                    }
                    <span class="text-muted-foreground text-sm whitespace-nowrap">
                      {{ m.schedule }} · last Run {{ m.lastRunAt ? timeAgo(m.lastRunAt) : 'never' }}
                    </span>
                  </li>
                }
              </ul>
            </div>
            <div hlmCardFooter>
              <a hlmBtn variant="link" size="sm" class="px-0" routerLink="../queries">
                Manage Queries <ng-icon name="lucideArrowRight" aria-hidden="true" />
              </a>
            </div>
          </section>
        </div>
      }
    }
  `,
})
export class UnifiedViewOverview {
  protected readonly ctx = inject(UnifiedViewContext);
  /** Parent route param (paramsInheritanceStrategy: 'always'). */
  readonly viewId = input('');

  private readonly eventStore = inject(MockEventStore);

  protected readonly detail = computed(() => getMockUnifiedViewDetail(this.viewId()));
  protected readonly overlap = computed(() => overlapPct(this.detail()?.observables ?? []));
  /** The view without its false positives: what the trend and New Observables count. */
  private readonly counted = computed(() => {
    const d = this.detail();
    return d
      ? {
          ...d,
          observables: d.observables.filter(
            (i) => !isFalsePositiveForAll(observableKey(i.type, i.value), i.queryIds),
          ),
        }
      : undefined;
  });
  protected readonly fpCount = computed(
    () => (this.detail()?.observables.length ?? 0) - (this.counted()?.observables.length ?? 0),
  );
  protected readonly new7d = computed(() => {
    const d = this.counted();
    return d ? newObservablesSince(d, 7, MOCK_NOW, this.tracked()) : 0;
  });
  protected readonly openAlerts = computed(
    () => this.detail()?.alerts.filter((a) => a.status === 'open').length ?? 0,
  );
  protected readonly contributions = computed(() => {
    const d = this.detail();
    return d ? contributions(d) : [];
  });
  protected readonly members = computed(() =>
    (this.detail()?.queries ?? []).map((q) => ({
      ...q,
      lastRunAt: getMockQueryDetail(q.id)?.runs[0]?.startedAt,
    })),
  );

  /** Mock clock; default range: last 30 days (one point per day). */
  protected readonly now = MOCK_NOW;
  protected readonly range = signal<DateRange>(
    presetRange(DEFAULT_DATE_RANGE_PRESETS[3], MOCK_NOW),
  );

  private readonly trend = computed(() => {
    const d = this.counted();
    return d ? viewTrend(d, 60, MOCK_NOW, this.tracked()) : [];
  });

  protected readonly rangePoints = computed(() => {
    const { from, to } = this.range();
    return this.trend().filter((p) => p.day + DAY > from.getTime() && p.day <= to.getTime());
  });

  /** Distinct and New Observables each on their own chart, so a few new Observables stay visible. */
  protected readonly charts = computed<TrendChart[]>(() => {
    const points = this.rangePoints();
    return [
      {
        label: 'Distinct Observables per day',
        description: this.distinctDescription(),
        series: [
          {
            name: 'Distinct Observables',
            kind: 'area',
            colorToken: '--chart-3',
            data: points.map((p) => [p.day, p.distinct] as const),
          },
        ],
      },
      {
        label: 'New Observables per day',
        description: this.newDescription(),
        series: [
          {
            name: 'New Observables',
            kind: 'bar',
            colorToken: '--chart-2',
            data: points.map((p) => [p.day, p.newObservables] as const),
          },
        ],
      },
    ];
  });

  /** Events of all member Queries, de-duplicated by name + date (e.g. one advisory on both Danfoss Queries). */
  protected readonly events = computed<ViewEvent[]>(() => {
    const byKey = new Map<string, { event: MockEvent; queryNames: string[] }>();
    for (const q of this.detail()?.queries ?? []) {
      for (const event of this.eventStore.forQuery(q.id)) {
        const key = `${event.name}|${event.date.getTime()}`;
        const entry = byKey.get(key) ?? { event, queryNames: [] };
        entry.queryNames.push(q.name);
        byKey.set(key, entry);
      }
    }
    const { from, to } = this.range();
    return [...byKey.values()]
      .sort((a, b) => a.event.date.getTime() - b.event.date.getTime())
      .map((e, i) => ({
        ...e,
        number: i + 1,
        changePct: distinctChange(this.trend(), e.event.date),
        inRange: e.event.date >= from && e.event.date <= to,
      }));
  });

  protected readonly chartMarkers = computed<ChartMarker[]>(() =>
    this.events()
      .filter((e) => e.inRange)
      .map((e) => ({ time: e.event.date.getTime(), label: String(e.number) })),
  );

  private readonly eventsText = computed(() => {
    const events = this.events()
      .filter((e) => e.inRange)
      .map((e) => `${e.event.name} on ${e.event.date.toLocaleDateString()}`);
    return events.length ? ` Events: ${events.join('; ')}.` : '';
  });

  protected readonly distinctDescription = computed(() => {
    const points = this.rangePoints();
    if (!points.length) {
      return 'No data in the selected range.';
    }
    const peak = points.reduce((a, b) => (b.distinct > a.distinct ? b : a));
    return (
      `${points.length} days: at most ${peak.distinct} distinct Observables on ${new Date(peak.day).toLocaleDateString()}.` +
      this.eventsText()
    );
  });

  protected readonly newDescription = computed(() => {
    const points = this.rangePoints();
    if (!points.length) {
      return 'No data in the selected range.';
    }
    const newTotal = points.reduce((n, p) => n + p.newObservables, 0);
    return (
      `${points.length} days: ${newTotal} new Observables (${this.trackedText()}).` +
      this.eventsText()
    );
  });

  /** Union of the members' Tracked Observable types. */
  protected readonly tracked = computed(() => {
    const d = this.detail();
    return d ? viewTrackedTypes(d) : [];
  });
  protected readonly trackedText = computed(() => typeList(this.tracked(), OBSERVABLE_TYPE_LABELS));

  protected readonly connectorLabels = CONNECTOR_LABELS;
  protected readonly categoryLabels = EVENT_CATEGORY_LABELS;
  protected readonly timeAgo = timeAgo;
  protected readonly abs = Math.abs;
}
