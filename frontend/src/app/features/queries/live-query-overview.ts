import { DatePipe, DecimalPipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  linkedSignal,
  signal,
  viewChild,
} from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideArrowRight,
  lucideBellOff,
  lucideBellRing,
  lucideChartLine,
  lucideHistory,
} from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import {
  allRange,
  type ChartMarker,
  DEFAULT_DATE_RANGE_PRESETS,
  type DateRange,
  FEW_POINTS,
  ExpandableText,
  presetRange,
  StatImports,
} from 'ui';
import type { ApiError } from '../../data-access/api-error';
import { AlertsApi } from '../../data-access/alerts-api';
import { AuthService } from '../../data-access/auth';
import { EventsApi, formatEventTime, toTrendEvent } from '../../data-access/events-api';
import { QueryObservablesApi } from '../../data-access/query-observables-api';
import type { MockEvent } from '../../mock/query-events';
import { AddEventDialog, type NewEvent } from './add-event-dialog';
import { type EventRow, EventsList } from './events-list';
import { ALERT_RULE_LABELS, OBSERVABLE_TYPE_LABELS } from '../../mock/query-detail';
import { typeList } from '../../mock/tracked-types';
import { formatDuration, timeAgo } from './format';
import { QueryContext } from './query-context';
import { QueryEmptyState } from './query-empty-state';
import { QueryRunsList } from './query-runs-list';
import { NextRunText } from './next-run-text';
import { confidenceLabel, tlpLabel } from './query-markings';
import { scheduleText } from './schedules';
import { type TrendChart, TrendCharts } from './trend-charts';
import { LocalUtcTimePipe } from './local-utc-time';

const dayStart = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate());
const onOrBefore = (a: Date, b: Date) => a.getTime() <= b.getTime();

/**
 * Overview tab of a real Query: key numbers and the Results charts from its Runs, active Alerts and recent
 * Runs, each with an empty state until there is data.
 */
@Component({
  selector: 'app-live-query-overview',
  imports: [
    DatePipe,
    LocalUtcTimePipe,
    DecimalPipe,
    RouterLink,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    StatImports,
    TrendCharts,
    QueryEmptyState,
    QueryRunsList,
    NextRunText,
    AddEventDialog,
    EventsList,
    ExpandableText,
  ],
  providers: [
    provideIcons({
      lucideArrowRight,
      lucideBellOff,
      lucideBellRing,
      lucideChartLine,
      lucideHistory,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="space-y-6">
      <ui-stats label="Key numbers">
        <ui-stat label="Total tracked Observables" [value]="totalValue()">
          across {{ ctx.runTotal() | number }} {{ ctx.runTotal() === 1 ? 'Run' : 'Runs' }}
        </ui-stat>
        <ui-stat label="Observables matching Assets" [value]="assetValue()">
          of the tracked types, without False positives
        </ui-stat>
        <ui-stat
          label="New Observables in last Run"
          [value]="newValue()"
          [tone]="(last()?.newObservables ?? 0) > 0 ? 'success' : 'default'"
        >
          {{ trackedText() }}
        </ui-stat>
        <ui-stat label="Last Run" [value]="lastRunValue()">
          @if (ctx.runs()[0]; as run) {
            @switch (run.status) {
              @case ('succeeded') {
                <span class="text-success">Succeeded in {{ duration(run) }}</span>
              }
              @case ('failed') {
                <span class="text-destructive">Failed</span>
              }
              @default {
                {{ statusText[run.status] }}
              }
            }
          } @else {
            No Runs yet
          }
        </ui-stat>
      </ui-stats>

      <div class="grid gap-6 lg:grid-cols-3">
        <section hlmCard class="min-w-0 lg:col-span-2" aria-labelledby="trend-title">
          <div hlmCardHeader>
            <h3 hlmCardTitle id="trend-title">Results</h3>
            <p hlmCardDescription>Results and new Observables per Run</p>
            <p class="text-muted-foreground text-sm">
              New Observables count:
              <strong class="text-foreground font-medium">{{ trackedText() }}</strong>
            </p>
            <div hlmCardAction>
              <app-add-event-dialog
                [maxDate]="now"
                [showTrigger]="canChange()"
                (added)="addEvent($event)"
                (changed)="changeEvent($event)"
              />
            </div>
          </div>
          <div hlmCardContent class="space-y-6">
            @if (complete().length) {
              <app-trend-charts
                [(range)]="range"
                [now]="now"
                [showAll]="true"
                [charts]="charts()"
                [markers]="markers()"
                [totals]="totals()"
                emptyText="No complete Runs in this date range."
              />
            } @else {
              <app-query-empty-state icon="lucideChartLine" title="No Results yet">
                Results and new Observables per Run show here after the first complete Run.
                <app-next-run-text [query]="query()" />
              </app-query-empty-state>
            }
            <section aria-labelledby="events-title" class="space-y-2">
              <h4 id="events-title" class="text-sm font-medium">Events</h4>
              @if (eventError(); as message) {
                <p role="alert" class="text-destructive text-sm">{{ message }}</p>
              }
              <app-events-list
                [rows]="eventRows()"
                [editable]="canChange() ? 'full' : false"
                (edit)="openEvent($event)"
                (remove)="removeEvent($event)"
              />
            </section>
          </div>
        </section>

        <div class="flex min-w-0 flex-col gap-6">
          <section hlmCard aria-labelledby="info-title">
            <div hlmCardHeader>
              <h3 hlmCardTitle id="info-title">Info</h3>
            </div>
            <div hlmCardContent>
              @if (query(); as q) {
                <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                  <dt class="text-muted-foreground">Author</dt>
                  <dd>{{ q.author.displayName }}</dd>
                  <dt class="text-muted-foreground">Description</dt>
                  <dd class="min-w-0">
                    @if (q.description) {
                      <ui-expandable-text
                        label="Full description"
                        [text]="q.description"
                        [maxLines]="4"
                        [maxChars]="240"
                      />
                    } @else {
                      <span class="text-muted-foreground">No description</span>
                    }
                  </dd>
                  <dt class="text-muted-foreground">Created</dt>
                  <dd>
                    <time [attr.datetime]="q.createdAt">{{
                      q.createdAt | date: 'mediumDate'
                    }}</time>
                  </dd>
                  <dt class="text-muted-foreground">Next Run</dt>
                  <dd>
                    @if (q.status === 'paused') {
                      Paused
                    } @else if (q.nextRunAt) {
                      <time [attr.datetime]="q.nextRunAt">{{ q.nextRunAt | localUtcTime }}</time>
                    } @else {
                      None within a year
                    }
                  </dd>
                  <dt class="text-muted-foreground">Schedule</dt>
                  <dd>{{ scheduleText(q.schedule) }}</dd>
                  <dt class="text-muted-foreground">Max results</dt>
                  <dd>{{ q.maxResults | number }} per Run</dd>
                  <dt class="text-muted-foreground">Tracked Observables</dt>
                  <dd>{{ trackedText() }}</dd>
                  <dt class="text-muted-foreground">Confidence</dt>
                  <dd>{{ confidenceLabel(q.confidence) }}</dd>
                  <dt class="text-muted-foreground">TLP marking</dt>
                  <dd>
                    <span hlmBadge variant="outline" class="font-mono">{{ tlpLabel(q.tlp) }}</span>
                  </dd>
                </dl>
              }
            </div>
          </section>

          <section hlmCard aria-labelledby="alerts-title">
            <div hlmCardHeader>
              <h3 hlmCardTitle id="alerts-title">Active alerts</h3>
              <p hlmCardDescription>
                @if (openAlerts(); as a) {
                  {{ a.open === 1 ? '1 open Alert' : a.open + ' open Alerts' }} of this Query
                } @else {
                  Open Alerts triggered by this Query
                }
              </p>
            </div>
            <div hlmCardContent>
              @if (openAlerts()?.items?.length) {
                <ul class="divide-y">
                  @for (a of openAlerts()?.items; track a.id) {
                    <li class="flex gap-3 py-3 first:pt-0 last:pb-0">
                      <ng-icon
                        name="lucideBellRing"
                        class="text-warning mt-0.5 shrink-0"
                        aria-hidden="true"
                      />
                      <div class="min-w-0 space-y-0.5">
                        <p class="text-sm font-medium">{{ ruleLabels[a.type] }}</p>
                        <p class="text-muted-foreground truncate text-sm" [attr.title]="a.summary">
                          {{ a.summary }}
                        </p>
                        <p class="text-muted-foreground text-xs">{{ ago(a.firedAt) }}</p>
                      </div>
                    </li>
                  }
                </ul>
              } @else {
                <app-query-empty-state icon="lucideBellOff" title="No open Alerts">
                  Alerts show here when one of this Query's Alert rules fires.
                </app-query-empty-state>
              }
            </div>
            <div hlmCardFooter>
              <a hlmBtn variant="link" size="sm" class="px-0" routerLink="../alerts">
                @if (openAlerts()?.open) {
                  View all Alerts
                } @else {
                  Manage alert rules
                }
                <ng-icon name="lucideArrowRight" aria-hidden="true" />
              </a>
            </div>
          </section>
        </div>
      </div>

      <section hlmCard aria-labelledby="runs-title">
        <div hlmCardHeader>
          <h3 hlmCardTitle id="runs-title">Recent runs</h3>
          <p hlmCardDescription>
            @if (ctx.runTotal()) {
              Last {{ recent().length }} of {{ ctx.runTotal() | number }} Runs
            } @else {
              The latest Runs of this Query
            }
          </p>
        </div>
        <div hlmCardContent>
          @if (recent().length) {
            <app-query-runs-list [runs]="recent()" />
          } @else {
            <app-query-empty-state icon="lucideHistory" title="No Runs yet">
              <app-next-run-text [query]="query()" />
            </app-query-empty-state>
          }
        </div>
        @if (recent().length) {
          <div hlmCardFooter>
            <a hlmBtn variant="link" size="sm" class="px-0" routerLink="../runs">
              View all runs <ng-icon name="lucideArrowRight" aria-hidden="true" />
            </a>
          </div>
        }
      </section>
    </div>
  `,
})
export class LiveQueryOverview {
  protected readonly ctx = inject(QueryContext);
  private readonly alertsApi = inject(AlertsApi);
  protected readonly ruleLabels = ALERT_RULE_LABELS;
  /** The newest 5 open Alerts and how many are open (Active alerts). */
  private readonly openAlertsRes = rxResource({
    params: () => (this.ctx.query.hasValue() ? this.ctx.query.value()?.id : undefined),
    stream: ({ params }) => this.alertsApi.list(params, { status: 'open', pageSize: 5 }),
  });
  protected readonly openAlerts = computed(() =>
    this.openAlertsRes.hasValue() ? this.openAlertsRes.value() : undefined,
  );

  protected ago(iso: string): string {
    return timeAgo(new Date(iso), new Date());
  }
  private readonly observablesApi = inject(QueryObservablesApi);
  protected readonly query = computed(() =>
    this.ctx.query.hasValue() ? this.ctx.query.value() : undefined,
  );
  protected readonly last = this.ctx.lastComplete;
  protected readonly scheduleText = scheduleText;
  protected readonly confidenceLabel = confidenceLabel;
  protected readonly tlpLabel = tlpLabel;
  protected readonly recent = computed(() => this.ctx.runs().slice(0, 5));
  protected readonly trackedText = computed(() =>
    typeList(this.query()?.trackedTypes ?? [], OBSERVABLE_TYPE_LABELS),
  );
  protected readonly statusText: Record<string, string> = {
    queued: 'Queued',
    fetching: 'Fetching',
    extracting: 'Extracting',
    skipped: 'Skipped',
  };

  /** When the newest Run started (or was scheduled, if it has not started). */
  protected readonly latest = computed(() => {
    const run = this.ctx.runs()[0];
    return run ? new Date(run.startedAt ?? run.scheduledFor) : undefined;
  });

  private readonly numbers = new Intl.NumberFormat('en');

  /** Unique Observables of the Tracked Observable types: the type facets of one minimal page. */
  private readonly observableTotals = rxResource({
    params: () => {
      this.ctx.dataVersion(); // reload when a Run ends
      const id = this.query()?.id;
      return id && this.last() ? { queryId: id, show: 'tracked' as const, pageSize: 1 } : undefined;
    },
    stream: ({ params }) => this.observablesApi.list(params),
  });
  protected readonly totalValue = computed(() => {
    if (!this.last()) {
      return '–';
    }
    const page = this.observableTotals.hasValue() ? this.observableTotals.value() : undefined;
    return page ? this.numbers.format(page.facets.types.reduce((n, f) => n + f.count, 0)) : '…';
  });
  /**
   * Distinct Observables that match an Asset, without False positives (the list's own count; only the Tracked
   * Observable types match, so the API counts those whatever `show`).
   */
  private readonly assetMatches = rxResource({
    params: () => {
      this.ctx.dataVersion(); // reload when a Run ends
      const id = this.query()?.id;
      return id && this.last() ? { queryId: id, show: 'all' as const, pageSize: 1 } : undefined;
    },
    stream: ({ params }) => this.observablesApi.list(params),
  });
  protected readonly assetValue = computed(() => {
    if (!this.last()) {
      return '–';
    }
    const page = this.assetMatches.hasValue() ? this.assetMatches.value() : undefined;
    return page ? this.numbers.format(page.assetMatches) : '…';
  });
  protected readonly newValue = computed(() => {
    const run = this.last();
    return run ? '+' + this.numbers.format(run.newObservables) : '–';
  });
  protected readonly lastRunValue = computed(() => {
    const at = this.latest();
    return at ? timeAgo(at, new Date()) : 'Not yet';
  });

  protected readonly now = new Date();
  /**
   * "All" while the Query has only a few complete Runs, so they sit in the middle of the chart; then the last
   * 7 days. Follows the Run count only when it crosses that line, so a picked range stays put.
   */
  protected readonly range = linkedSignal<boolean, DateRange>({
    source: () => this.complete().length <= FEW_POINTS,
    computation: (few) =>
      few ? allRange(this.now) : presetRange(DEFAULT_DATE_RANGE_PRESETS[1], this.now),
  });

  /** Complete Runs, oldest first. Only complete Runs count (docs/PRODUCT.md: Run). */
  protected readonly complete = computed(() =>
    this.ctx
      .runs()
      .filter((r) => r.status === 'succeeded' && r.startedAt)
      .map((r) => ({ at: Date.parse(r.startedAt ?? r.scheduledFor), run: r }))
      .reverse(),
  );
  private readonly inRange = computed(() => {
    const { from, to } = this.range();
    return this.complete().filter((p) => p.at >= from.getTime() && p.at <= to.getTime());
  });

  private readonly eventsApi = inject(EventsApi);
  private readonly auth = inject(AuthService);
  private readonly eventDialog = viewChild.required(AddEventDialog);
  protected readonly eventError = signal('');
  /** Admins change any Query's Events, Analysts their own (ADR-0010). */
  protected readonly canChange = computed(() => {
    const me = this.auth.user();
    return (
      !!me && (me.role === 'admin' || (me.role === 'analyst' && this.query()?.author.id === me.id))
    );
  });

  /** The Query's Events by date, with the exposure change worked out by the server. */
  private readonly events = rxResource({
    params: () => {
      this.ctx.dataVersion(); // the exposure change moves when a Run ends
      return this.query()?.id;
    },
    stream: ({ params }) => this.eventsApi.list(params),
  });
  protected readonly eventRows = computed<EventRow[]>(() => {
    const { from, to } = this.range();
    return (this.events.hasValue() ? (this.events.value() ?? []) : []).map((e, i) => {
      const event = toTrendEvent(e);
      return {
        event,
        number: i + 1,
        change: e.exposure ?? null,
        inRange: onOrBefore(dayStart(from), event.date) && onOrBefore(dayStart(event.date), to),
      };
    });
  });
  protected readonly markers = computed<ChartMarker[]>(() =>
    this.eventRows()
      .filter((row) => row.inRange)
      .map(({ event, number }) => ({ time: event.date.getTime(), label: String(number) })),
  );
  /** Events in range, for the charts' text alternatives. */
  private readonly eventsText = computed(() => {
    const parts = this.eventRows()
      .filter((row) => row.inRange)
      .map(({ event, change }) => {
        const effect = change
          ? `, Results ${change.pct > 0 ? '+' : ''}${change.pct}% in the 7 days after`
          : '';
        return `${event.name} on ${formatEventTime(event.date)}${effect}`;
      });
    return parts.length ? ` Events: ${parts.join('; ')}.` : '';
  });

  protected addEvent(event: NewEvent): Promise<void> {
    return this.saveEvent(() => this.eventsApi.create(this.query()?.id ?? '', event));
  }

  protected changeEvent(event: MockEvent): Promise<void> {
    return this.saveEvent(() => this.eventsApi.update(this.query()?.id ?? '', event));
  }

  protected removeEvent(id: string): Promise<void> {
    return this.saveEvent(() => this.eventsApi.remove(this.query()?.id ?? '', id));
  }

  protected openEvent(id: string): void {
    const row = this.eventRows().find((r) => r.event.id === id);
    if (row) {
      this.eventDialog().open(row.event);
    }
  }

  private async saveEvent(request: () => Promise<unknown>): Promise<void> {
    this.eventError.set('');
    try {
      await request();
    } catch (e) {
      this.eventError.set((e as ApiError).message);
    } finally {
      this.events.reload();
    }
  }

  protected readonly charts = computed<TrendChart[]>(() => {
    const points = this.inRange();
    const describe = (what: string, pick: (r: (typeof points)[number]['run']) => number) =>
      (points.length
        ? `${points.length} complete Runs: ${points.reduce((n, p) => n + pick(p.run), 0)} ${what} in total.`
        : 'No complete Runs in the selected range.') + this.eventsText();
    return [
      {
        label: 'Volume per Run',
        description: describe('Results', (r) => r.results),
        series: [
          {
            name: 'Results',
            kind: 'area',
            colorToken: '--chart-3',
            data: points.map((p) => [p.at, p.run.results] as const),
          },
        ],
      },
      {
        label: 'New Observables per Run',
        description: describe(`new Observables (${this.trackedText()})`, (r) => r.newObservables),
        series: [
          {
            name: 'New Observables',
            kind: 'bar',
            colorToken: '--chart-2',
            data: points.map((p) => [p.at, p.run.newObservables] as const),
          },
        ],
      },
    ];
  });

  protected readonly totals = computed(() => {
    const points = this.inRange();
    return [
      { label: 'Runs', value: points.length },
      {
        label: 'Results',
        value: points.reduce((n, p) => n + p.run.results, 0),
        token: '--chart-3',
      },
      {
        label: 'New Observables',
        value: points.reduce((n, p) => n + p.run.newObservables, 0),
        token: '--chart-2',
      },
    ];
  });

  protected duration(run: { startedAt: string | null; finishedAt: string | null }): string {
    return run.startedAt && run.finishedAt
      ? formatDuration(Date.parse(run.finishedAt) - Date.parse(run.startedAt))
      : '–';
  }
}
