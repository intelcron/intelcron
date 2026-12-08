import { LiveQueryOverview } from './live-query-overview';
import { QueryContext } from './query-context';
import { DecimalPipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  linkedSignal,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideArrowRight, lucideBellRing } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import {
  allRange,
  type ChartMarker,
  DEFAULT_DATE_RANGE_PRESETS,
  type DateRange,
  FEW_POINTS,
  presetRange,
  StatImports,
} from 'ui';
import {
  ALERT_RULE_LABELS,
  getMockQueryDetail,
  OBSERVABLE_TYPE_LABELS,
  type ObservableType,
  MOCK_NOW,
} from '../../mock/query-detail';
import { setTrackedTypes, trackedTypes, typeList } from '../../mock/tracked-types';
import { falsePositiveCount, newObservablesWithoutFp } from '../../mock/false-positives';
import { TrackedTypesDialog } from './tracked-types-dialog';
import { MockEventStore } from '../../mock/query-events';
import { AddEventDialog, type NewEvent } from './add-event-dialog';
import { type EventRow, EventsList } from './events-list';
import { exposureChange } from './exposure-change';
import { formatDuration, timeAgo } from './format';
import { RunsTable } from './runs-table';
import { type TrendChart, TrendCharts } from './trend-charts';

/** Overview tab: key numbers, Observable trend, active Alerts and recent Runs. */
@Component({
  selector: 'app-query-overview',
  imports: [
    LiveQueryOverview,
    DecimalPipe,
    RouterLink,
    NgIcon,
    HlmCardImports,
    HlmButtonImports,
    RunsTable,
    TrackedTypesDialog,
    StatImports,
    TrendCharts,
    AddEventDialog,
    EventsList,
  ],
  providers: [provideIcons({ lucideArrowRight, lucideBellRing })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (detail(); as d) {
      <div class="space-y-6">
        <!-- Key numbers: a compact strip, so the Results card stays near the top -->
        <ui-stats label="Key numbers">
          <ui-stat label="Total Observables extracted" [value]="d.observables.length | number"
            >across {{ d.runs.length }} Runs</ui-stat
          >
          <ui-stat
            label="Unique IPs in last Run"
            [value]="lastSuccessfulRun()?.uniqueIps ?? 0 | number"
          >
            of {{ lastSuccessfulRun()?.results ?? 0 | number }} Results
          </ui-stat>
          <ui-stat
            label="New Observables in last Run"
            [value]="'+' + (lastRunNew() | number)"
            [tone]="lastRunNew() > 0 ? 'success' : 'default'"
          >
            {{ trackedText() }}
          </ui-stat>
          <ui-stat label="Last Run" [value]="timeAgo(d.runs[0].startedAt)">
            @if (d.runs[0].status === 'succeeded') {
              <span class="text-success"
                >Succeeded in {{ formatDuration(d.runs[0].durationMs) }}</span
              >
            } @else {
              <span class="text-destructive">Failed</span>
            }
          </ui-stat>
        </ui-stats>

        <div class="grid gap-6 lg:grid-cols-3">
          <!-- Results: volume and Observables in two charts (one shared date range and Events), so a handful of
               new Observables stays visible next to thousands of Results -->
          <section hlmCard class="min-w-0 lg:col-span-2" aria-labelledby="trend-title">
            <div hlmCardHeader>
              <h3 hlmCardTitle id="trend-title">Results</h3>
              <p hlmCardDescription>Results and new Observables per Run, with real-world events</p>
              <p class="text-muted-foreground flex flex-wrap items-center gap-x-2 text-sm">
                <span
                  >New Observables count:
                  <strong class="text-foreground font-medium">{{ trackedText() }}</strong></span
                >
                @if (fpCount(); as fp) {
                  <a
                    routerLink="../observables"
                    [queryParams]="{ fp: 'only', show: 'all' }"
                    class="underline-offset-4 hover:underline"
                  >
                    {{ fp }} false {{ fp === 1 ? 'positive' : 'positives' }} left out
                  </a>
                }
                <app-tracked-types-dialog
                  [connector]="d.query.connector"
                  [value]="tracked()"
                  (saved)="saveTracked($event)"
                />
              </p>
              <div hlmCardAction>
                <app-add-event-dialog [maxDate]="now" (added)="addEvent($event)" />
              </div>
            </div>
            <div hlmCardContent>
              <app-trend-charts
                [(range)]="range"
                [now]="now"
                [showAll]="true"
                [charts]="charts()"
                [markers]="chartMarkers()"
                [totals]="rangeTotals()"
                emptyText="No Runs in this date range."
              >
                <section aria-labelledby="events-title" class="space-y-2">
                  <h4 id="events-title" class="text-sm font-medium">Events</h4>
                  <app-events-list [rows]="eventRows()" (remove)="removeEvent($event)" />
                </section>
              </app-trend-charts>
            </div>
          </section>

          <!-- Active alerts -->
          <section hlmCard aria-labelledby="alerts-title">
            <div hlmCardHeader>
              <h3 hlmCardTitle id="alerts-title">Active alerts</h3>
              <p hlmCardDescription>Open Alerts triggered by this Query</p>
            </div>
            <div hlmCardContent>
              @if (openAlerts().length) {
                <ul class="divide-y">
                  @for (alert of openAlerts(); track alert.id) {
                    <li class="flex gap-3 py-3 first:pt-0 last:pb-0">
                      <ng-icon
                        name="lucideBellRing"
                        class="text-warning mt-0.5 shrink-0"
                        aria-hidden="true"
                      />
                      <div class="min-w-0 space-y-0.5">
                        <p class="text-sm font-medium">{{ ruleLabels[alert.type] }}</p>
                        <p class="text-muted-foreground truncate text-sm">{{ alert.summary }}</p>
                        <p class="text-muted-foreground text-xs">{{ timeAgo(alert.firedAt) }}</p>
                      </div>
                    </li>
                  }
                </ul>
              } @else {
                <p class="text-muted-foreground text-sm">No open Alerts.</p>
              }
            </div>
            <div hlmCardFooter>
              <a hlmBtn variant="link" size="sm" class="px-0" routerLink="../alerts">
                Manage alert rules <ng-icon name="lucideArrowRight" aria-hidden="true" />
              </a>
            </div>
          </section>
        </div>

        <!-- Recent runs -->
        <section hlmCard aria-labelledby="runs-title">
          <div hlmCardHeader>
            <h3 hlmCardTitle id="runs-title">Recent runs</h3>
            <p hlmCardDescription>Last 5 of {{ d.runs.length }} Runs</p>
          </div>
          <div hlmCardContent>
            <app-runs-table [runs]="recentRuns()" [newOf]="newOf()" caption="Recent runs" />
          </div>
          <div hlmCardFooter>
            <a hlmBtn variant="link" size="sm" class="px-0" routerLink="../runs">
              View all runs <ng-icon name="lucideArrowRight" aria-hidden="true" />
            </a>
          </div>
        </section>
      </div>
    } @else if (!ctx.isMock()) {
      <app-live-query-overview />
    }
  `,
})
export class QueryOverview {
  /** Parent route param (paramsInheritanceStrategy: 'always'). */
  readonly queryId = input('');

  protected readonly ctx = inject(QueryContext);
  protected readonly detail = computed(() => getMockQueryDetail(this.queryId()));
  protected readonly lastSuccessfulRun = computed(() =>
    this.detail()?.runs.find((r) => r.status === 'succeeded'),
  );
  protected readonly recentRuns = computed(() => this.detail()?.runs.slice(0, 5) ?? []);
  protected readonly openAlerts = computed(
    () => this.detail()?.alerts.filter((a) => a.status === 'open') ?? [],
  );

  /** Mock clock; presets count back from here. Default range: last 7 days, or "All" with only a few complete Runs. */
  protected readonly now = MOCK_NOW;
  protected readonly range = linkedSignal<boolean, DateRange>({
    source: () =>
      (this.detail()?.runs ?? []).filter((r) => r.status === 'succeeded').length <= FEW_POINTS,
    computation: (few) =>
      few ? allRange(MOCK_NOW) : presetRange(DEFAULT_DATE_RANGE_PRESETS[1], MOCK_NOW),
  });

  /** Successful Runs in the selected range, oldest first. Failed Runs have no Results to plot. */
  protected readonly rangeRuns = computed(() => {
    const { from, to } = this.range();
    return (this.detail()?.runs ?? [])
      .filter((r) => r.status === 'succeeded' && r.startedAt >= from && r.startedAt <= to)
      .reverse();
  });

  private readonly eventStore = inject(MockEventStore);

  /** Events of this Query, oldest first, with the exposure change around each. */
  protected readonly eventRows = computed<EventRow[]>(() => {
    const runs = this.detail()?.runs ?? [];
    const { from, to } = this.range();
    return this.eventStore.forQuery(this.queryId()).map((event, i) => ({
      event,
      number: i + 1,
      change: exposureChange(runs, event.date),
      inRange: event.date >= from && event.date <= to,
    }));
  });

  protected readonly chartMarkers = computed<ChartMarker[]>(() =>
    this.eventRows()
      .filter((row) => row.inRange)
      .map(({ event, number }) => ({ time: event.date.getTime(), label: String(number) })),
  );

  protected addEvent(event: NewEvent): void {
    this.eventStore.add(this.queryId(), event);
  }

  protected removeEvent(id: string): void {
    this.eventStore.remove(this.queryId(), id);
  }

  private readonly points = computed(() => {
    const runs = this.rangeRuns();
    return (pick: (r: (typeof runs)[number]) => number) =>
      runs.map((r) => [r.startedAt.getTime(), pick(r)] as const);
  });

  /** Volume and New Observables each on their own chart, so a few new Observables stay visible next to thousands of Results. */
  protected readonly charts = computed<TrendChart[]>(() => [
    {
      label: 'Volume per Run',
      description: this.volumeDescription(),
      series: [
        {
          name: 'Results',
          kind: 'area',
          colorToken: '--chart-3',
          data: this.points()((r) => r.results),
        },
      ],
    },
    {
      label: 'New Observables per Run',
      description: this.observableDescription(),
      series: [
        {
          name: 'New Observables',
          kind: 'bar',
          colorToken: '--chart-2',
          data: this.points()((r) => this.newOf()(r)),
        },
      ],
    },
  ]);

  protected readonly rangeTotals = computed(() => {
    const runs = this.rangeRuns();
    const sum = (pick: (r: (typeof runs)[number]) => number) =>
      runs.reduce((n, r) => n + pick(r), 0);
    return [
      { label: 'Runs', value: runs.length },
      { label: 'Results', value: sum((r) => r.results), token: '--chart-3' },
      { label: 'New Observables', value: sum((r) => this.newOf()(r)), token: '--chart-2' },
    ];
  });

  /** Events in range, for the text alternatives of both charts. */
  private readonly eventsText = computed(() => {
    const events = this.eventRows()
      .filter((row) => row.inRange)
      .map(({ event, change }) => {
        const effect = change
          ? `, Results ${change.pct > 0 ? '+' : ''}${change.pct}% in the 7 days after`
          : '';
        return `${event.name} on ${event.date.toLocaleDateString()}${effect}`;
      });
    return events.length ? ` Events: ${events.join('; ')}.` : '';
  });

  /** Text alternative for the volume chart (screen readers). */
  protected readonly volumeDescription = computed(() => {
    const runs = this.rangeRuns();
    if (!runs.length) {
      return 'No Runs in the selected range.';
    }
    const total = runs.reduce((n, r) => n + r.results, 0);
    const peak = runs.reduce((a, b) => (b.results > a.results ? b : a));
    return (
      `${runs.length} successful Runs: ${total} Results in total. ` +
      `Peak of ${peak.results} Results on ${peak.startedAt.toLocaleString()}.` +
      this.eventsText()
    );
  });

  /** Text alternative for the New Observables chart (screen readers). */
  protected readonly observableDescription = computed(() => {
    const runs = this.rangeRuns();
    if (!runs.length) {
      return 'No Runs in the selected range.';
    }
    const newTotal = runs.reduce((n, r) => n + this.newOf()(r), 0);
    const peak = runs.reduce((a, b) => (this.newOf()(b) > this.newOf()(a) ? b : a));
    return (
      `${runs.length} successful Runs: ${newTotal} new Observables in total (${this.trackedText()}). ` +
      `Most new Observables: ${this.newOf()(peak)} on ${peak.startedAt.toLocaleString()}.` +
      this.eventsText()
    );
  });

  /** Tracked Observable types decide what counts as new (recalculated over all Runs when changed). */
  protected readonly tracked = computed(() => {
    const q = this.detail()?.query;
    return q ? trackedTypes(q) : [];
  });
  protected readonly trackedText = computed(() => typeList(this.tracked(), OBSERVABLE_TYPE_LABELS));
  /** New Observables per Run: tracked types, without false positives. */
  protected readonly newOf = computed(() => {
    const d = this.detail();
    return d ? newObservablesWithoutFp(d, this.tracked()) : () => 0;
  });
  protected readonly fpCount = computed(() => falsePositiveCount(this.queryId()));
  protected readonly lastRunNew = computed(() => {
    const run = this.lastSuccessfulRun();
    return run ? this.newOf()(run) : 0;
  });

  protected saveTracked(types: ObservableType[]): void {
    setTrackedTypes(this.queryId(), types);
  }

  protected readonly ruleLabels = ALERT_RULE_LABELS;
  protected readonly timeAgo = timeAgo;
  protected readonly formatDuration = formatDuration;
}
