import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, model } from '@angular/core';
import {
  type ChartMarker,
  type DateRange,
  DateRangeFilter,
  type TimeSeries,
  TimeSeriesChart,
} from 'ui';

/** One chart in the stack: accessible name, text alternative and its series. */
export interface TrendChart {
  label: string;
  description: string;
  series: readonly TimeSeries[];
}

/** A total over the selected range, with the colour token of its series (if any). */
export interface TrendTotal {
  label: string;
  value: number;
  token?: string;
}

/**
 * Body of a trend card (Query and Unified view Overviews): one date range for a stack of charts
 * that share the same Event markers, optional totals, then projected content (e.g. the Events list).
 * Volume and new Observables get a chart each, so a handful of new Observables stays visible next to thousands of Results.
 */
@Component({
  selector: 'app-trend-charts',
  imports: [DecimalPipe, DateRangeFilter, TimeSeriesChart],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block space-y-4' },
  template: `
    <ui-date-range-filter [(value)]="range" [now]="now()" />
    @if (totals().length) {
      <dl class="grid auto-cols-fr grid-flow-col gap-3" aria-label="Totals in selected range">
        @for (total of totals(); track total.label) {
          <div class="rounded-md border px-3 py-2">
            <dt class="text-muted-foreground flex items-center gap-1.5 text-xs">
              @if (total.token) {
                <span
                  class="size-2 rounded-full"
                  [style.background]="'var(' + total.token + ')'"
                  aria-hidden="true"
                ></span>
              }
              {{ total.label }}
            </dt>
            <dd class="text-lg font-semibold tabular-nums">{{ total.value | number }}</dd>
          </div>
        }
      </dl>
    }
    @if (hasData()) {
      @for (chart of charts(); track chart.label) {
        <ui-time-series-chart
          [label]="chart.label"
          [description]="chart.description"
          [series]="chart.series"
          [markers]="markers()"
          [span]="span()"
          [height]="height()"
        />
      }
    } @else {
      <p
        class="text-muted-foreground flex items-center justify-center rounded-md border border-dashed text-sm"
        [style.height.px]="height()"
      >
        {{ emptyText() }}
      </p>
    }
    <ng-content />
  `,
})
export class TrendCharts {
  readonly range = model.required<DateRange>();
  readonly now = input.required<Date>();
  readonly charts = input.required<readonly TrendChart[]>();
  readonly markers = input<readonly ChartMarker[]>([]);
  readonly totals = input<readonly TrendTotal[]>([]);
  readonly emptyText = input('No data in this date range.');
  /** The selected date range on the x-axis, stretched to include any marker in it (e.g. an Event at noon today). */
  protected readonly span = computed(() => {
    const { from, to } = this.range();
    const latest = Math.max(to.getTime(), ...this.markers().map((m) => m.time));
    return { min: from.getTime(), max: latest };
  });
  /** Height of each chart in px. */
  readonly height = input(200);

  protected readonly hasData = computed(() =>
    this.charts().some((c) => c.series.some((s) => s.data.length)),
  );
}
