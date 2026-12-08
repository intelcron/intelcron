import { DatePipe, DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, linkedSignal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmCardImports } from '@spartan-ng/helm/card';
import {
  ALL_RANGE,
  allRange,
  type ChartMarker,
  DEFAULT_DATE_RANGE_PRESETS,
  type DateRange,
  ExpandableText,
  FEW_POINTS,
  presetRange,
  Stat,
  Stats,
} from 'ui';
import { formatEventTime } from '../../data-access/events-api';
import { UnifiedViewsApi, type ViewEvent } from '../../data-access/unified-views-api';
import { EVENT_CATEGORY_LABELS } from '../../mock/query-events';
import { type TrendChart, TrendCharts } from '../queries/trend-charts';
import { type ContributionItem, ContributionBars } from './contribution-bars';
import { LiveViewTab } from './live-view-tab';
import { UnifiedViewContext } from './unified-view-context';

const day = (d: Date) => d.toISOString().slice(0, 10);
/** "All" asks for this many days, today included: the most the trend API gives in one request (both ends count). */
const ALL_DAYS = 400;

/**
 * The Overview tab of a real Unified view (U2): key numbers (distinct Observables, overlap, Observables new in the view in the
 * last 7 days; Open alerts once Alerting exists), the trend of distinct and new Observables per day with the member
 * Queries' Events as markers, who found what, and the member Queries. All within the members' Tracked Observable types
 * together, without False positives.
 */
@Component({
  selector: 'app-live-view-overview',
  imports: [
    DatePipe,
    DecimalPipe,
    HlmBadgeImports,
    HlmCardImports,
    Stat,
    Stats,
    TrendCharts,
    ContributionBars,
    ExpandableText,
    LiveViewTab,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block space-y-6' },
  template: `
    <ui-stats label="Key numbers">
      <ui-stat label="Distinct Observables" [value]="summary()?.distinct ?? 0 | number"
        >Across the Queries, tracked types</ui-stat
      >
      <ui-stat label="Overlap" [value]="(summary()?.overlapPct ?? 0) + '%'"
        >Found by more than one Query</ui-stat
      >
      <ui-stat label="New Observables (7 days)" [value]="summary()?.newObservables7d ?? 0 | number"
        >New in this view</ui-stat
      >
      <ui-stat label="Open alerts" value="—">Alert rules on views are coming soon</ui-stat>
    </ui-stats>

    <div class="grid gap-6 lg:grid-cols-3">
      <section hlmCard class="min-w-0 lg:col-span-2" aria-labelledby="view-trend-title">
        <div hlmCardHeader>
          <h3 hlmCardTitle id="view-trend-title">Observables</h3>
          <p hlmCardDescription>
            Distinct and new Observables per day across all member Queries, with their Events
          </p>
        </div>
        <div hlmCardContent>
          <app-trend-charts
            [(range)]="range"
            [now]="now"
            [showAll]="true"
            [charts]="charts()"
            [markers]="markers()"
            emptyText="No Observables in this date range."
          >
            @if (eventRows().length) {
              <section aria-labelledby="view-events-title" class="space-y-2">
                <h4 id="view-events-title" class="text-sm font-medium">
                  Events from member Queries
                </h4>
                <ul class="divide-y rounded-md border">
                  @for (e of eventRows(); track e.item.event.id) {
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
                            categoryLabels[e.item.event.category]
                          }}</span>
                          <span class="text-sm font-medium">{{ e.item.event.name }}</span>
                        </div>
                        <p class="text-muted-foreground text-xs">
                          <time [attr.datetime]="e.item.event.date">{{
                            e.item.event.date | date: 'MMM d, y, HH:mm'
                          }}</time>
                          · on
                          {{ e.item.query.name }}
                          @if (!e.inRange) {
                            · outside the selected range
                          }
                        </p>
                      </div>
                      <p class="shrink-0 text-sm tabular-nums">
                        @if (e.item.event.exposure; as x) {
                          <strong
                            >{{ x.pct > 0 ? '+' : x.pct < 0 ? '−' : '' }}{{ abs(x.pct) }}%</strong
                          >
                          <span class="text-muted-foreground"> Results after (7 days)</span>
                        } @else {
                          <span class="text-muted-foreground">Too early to compare</span>
                        }
                      </p>
                    </li>
                  }
                </ul>
                <p class="text-muted-foreground text-xs">Events are added on a Query's Overview.</p>
              </section>
            }
          </app-trend-charts>
        </div>
      </section>

      <div class="flex min-w-0 flex-col gap-6">
        <section hlmCard aria-labelledby="view-info-title">
          <div hlmCardHeader>
            <h3 hlmCardTitle id="view-info-title">Info</h3>
          </div>
          <div hlmCardContent>
            @if (view(); as v) {
              <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                <dt class="text-muted-foreground">Author</dt>
                <dd>{{ v.author.displayName }}</dd>
                <dt class="text-muted-foreground">Description</dt>
                <dd class="min-w-0">
                  @if (v.description) {
                    <ui-expandable-text
                      label="Full description"
                      [text]="v.description"
                      [maxLines]="4"
                      [maxChars]="240"
                    />
                  } @else {
                    <span class="text-muted-foreground">No description</span>
                  }
                </dd>
              </dl>
            }
          </div>
        </section>

        <section hlmCard aria-labelledby="who-title">
          <div hlmCardHeader>
            <h3 hlmCardTitle id="who-title">Who found what</h3>
            <p hlmCardDescription>
              Distinct Observables per Query, and how many only that Query found
            </p>
          </div>
          <div hlmCardContent>
            <app-contribution-bars [items]="contributions()" />
          </div>
        </section>
      </div>
    </div>

    <app-live-view-tab tab="queries" />
  `,
})
export class LiveViewOverview {
  private readonly api = inject(UnifiedViewsApi);
  private readonly ctx = inject(UnifiedViewContext);

  protected readonly now = new Date();
  /**
   * "All" while the view has Observables on only a few days, so they sit in the middle of the chart; then the
   * last 7 days. Decided once the "All" trend is in, and only changes when that crosses the line, so a picked
   * range stays put.
   */
  protected readonly range = linkedSignal<boolean, DateRange>({
    source: () =>
      !this.allTrend.hasValue() || (this.allTrend.value()?.days.length ?? 0) <= FEW_POINTS,
    computation: (few) =>
      few ? allRange(this.now) : presetRange(DEFAULT_DATE_RANGE_PRESETS[1], this.now),
  });
  protected readonly categoryLabels = EVENT_CATEGORY_LABELS;
  protected readonly abs = Math.abs;
  protected readonly view = this.ctx.value;

  // Each read also follows the view's version, so adding or removing a member reloads it.
  protected readonly summaryRes = rxResource({
    params: () => ({ id: this.ctx.viewId(), version: this.ctx.etag() }),
    stream: ({ params }) => this.api.summary(params.id),
  });
  protected readonly summary = computed(() =>
    this.summaryRes.hasValue() ? this.summaryRes.value() : undefined,
  );

  /** The last `ALL_DAYS` days: the data of "All", and what picks the range the Overview opens on. */
  private readonly allTrend = rxResource({
    params: () => ({ id: this.ctx.viewId(), version: this.ctx.etag() }),
    stream: ({ params }) =>
      this.api.trend(
        params.id,
        day(new Date(this.now.getTime() - (ALL_DAYS - 1) * 86_400_000)),
        day(this.now),
      ),
  });
  /** The picked range; none for "All", which uses `allTrend`. */
  private readonly rangeTrend = rxResource({
    params: () =>
      this.range().preset === ALL_RANGE
        ? undefined
        : {
            id: this.ctx.viewId(),
            version: this.ctx.etag(),
            from: day(this.range().from),
            to: day(this.range().to),
          },
    stream: ({ params }) => this.api.trend(params.id, params.from, params.to),
  });
  private readonly days = computed(() => {
    const trend = this.range().preset === ALL_RANGE ? this.allTrend : this.rangeTrend;
    return (trend.hasValue() ? (trend.value()?.days ?? []) : []).map((d) => ({
      at: Date.parse(`${d.date}T00:00:00Z`),
      distinct: d.distinct,
      newObservables: d.new,
    }));
  });

  private readonly events = rxResource({
    params: () => ({ id: this.ctx.viewId(), version: this.ctx.etag() }),
    stream: ({ params }) => this.api.events(params.id),
  });
  /** Events numbered by date and time, with whether they fall in the selected range. */
  protected readonly eventRows = computed(() => {
    const items: ViewEvent[] = this.events.hasValue() ? (this.events.value() ?? []) : [];
    const { from, to } = this.range();
    return items.map((item, i) => {
      const at = Date.parse(item.event.date);
      return { item, number: i + 1, at, inRange: at >= from.getTime() && at <= to.getTime() };
    });
  });
  protected readonly markers = computed<ChartMarker[]>(() =>
    this.eventRows()
      .filter((e) => e.inRange)
      .map((e) => ({ time: e.at, label: String(e.number) })),
  );

  protected readonly charts = computed<TrendChart[]>(() => {
    const days = this.days();
    const events = this.eventRows()
      .filter((e) => e.inRange)
      .map((e) => `${e.item.event.name} on ${formatEventTime(new Date(e.at))}`);
    const eventsText = events.length ? ` Events: ${events.join('; ')}.` : '';
    const total = (pick: (d: (typeof days)[number]) => number) =>
      days.reduce((n, d) => n + pick(d), 0);
    return [
      {
        label: 'Distinct Observables per day',
        description:
          (days.length
            ? `${days.length} days with Observables, up to ${Math.max(...days.map((d) => d.distinct))} distinct Observables a day.`
            : 'No Observables in the selected range.') + eventsText,
        series: [
          {
            name: 'Distinct Observables',
            kind: 'area',
            colorToken: '--chart-3',
            data: days.map((d) => [d.at, d.distinct] as const),
          },
        ],
      },
      {
        label: 'New Observables per day',
        description: `${total((d) => d.newObservables)} Observables new in this view in the selected range.${eventsText}`,
        series: [
          {
            name: 'New Observables',
            kind: 'bar',
            colorToken: '--chart-2',
            data: days.map((d) => [d.at, d.newObservables] as const),
          },
        ],
      },
    ];
  });

  protected readonly contributions = computed<ContributionItem[]>(() =>
    (this.summary()?.members ?? []).map((m) => ({
      query: m.query,
      found: m.found,
      unique: m.unique,
    })),
  );
}
