import { DOCUMENT } from '@angular/common';
import {
  afterRenderEffect,
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import type { ECharts, EChartsCoreOption } from 'echarts/core';
import { NgxEchartsDirective, provideEchartsCore } from 'ngx-echarts';
import { ThemeService } from '../theme/theme.service';
import { type ChartPalette, resolveChartPalette } from './chart-palette';

export type TimeSeriesKind = 'area' | 'line' | 'bar';

export interface TimeSeries {
  name: string;
  kind: TimeSeriesKind;
  /** Design token for the series colour, e.g. '--chart-1'. */
  colorToken: string;
  /** [timestamp (ms), value] pairs, oldest first. */
  data: readonly (readonly [number, number])[];
  /** Plot on the right-hand axis with its own scale (for small values next to large ones). */
  secondaryAxis?: boolean;
  /** Name shown above the right-hand axis (first secondary series wins). */
  axisName?: string;
}

/** A point in time marked with a vertical line and label, e.g. a real-world event. */
export interface ChartMarker {
  /** Timestamp (ms). */
  time: number;
  /** Short label in a pill above the line, e.g. "1"; keep it to a few characters. */
  label: string;
  /** Design token for the line colour; default: foreground. */
  colorToken?: string;
}

/** A time span on the x-axis, in ms since epoch. */
export interface TimeSpan {
  min: number;
  max: number;
}

/**
 * Time-series chart (line, area and bar series on one time axis, optional right-hand axis), built on ECharts via
 * ngx-echarts (ADR-0003). Optional `markers` draw labelled vertical lines (e.g. events). Colours come from design tokens and follow light/dark mode.
 * Accessible name via `label`; `description` is the text alternative for screen readers.
 * With `selectable`, dragging across the chart emits the picked span (`spanSelect`); dragging needs a pointer, so
 * pages offer another way to pick a range too (e.g. `ui-date-range-filter`, WCAG 2.5.7).
 */
@Component({
  selector: 'ui-time-series-chart',
  imports: [NgxEchartsDirective],
  providers: [
    provideEchartsCore({ echarts: () => import('./echarts-setup').then((m) => m.echarts) }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block' },
  template: `
    <figure class="m-0">
      <div role="img" [attr.aria-label]="label()" [attr.aria-describedby]="descriptionId">
        <!-- Drawing is hidden from assistive tech; the label + description above carry the meaning. -->
        <div
          echarts
          aria-hidden="true"
          [options]="options()"
          [initOpts]="{ renderer: 'svg' }"
          (chartInit)="chart.set($event)"
          (chartBrushEnd)="brushed($event)"
          class="w-full"
          [style.height.px]="height()"
        ></div>
      </div>
      <figcaption [id]="descriptionId" class="sr-only">{{ description() }}</figcaption>
    </figure>
  `,
})
export class TimeSeriesChart {
  private static nextId = 0;
  private readonly document = inject(DOCUMENT);
  private readonly theme = inject(ThemeService);

  readonly series = input.required<readonly TimeSeries[]>();
  /** Accessible name, e.g. "Observables per Run". */
  readonly label = input.required<string>();
  /** Text alternative summarising the data. */
  readonly description = input('');
  readonly height = input(288);
  /** Vertical marker lines. Pass only markers inside the plotted time span. */
  readonly markers = input<readonly ChartMarker[]>([]);
  /**
   * Time span of the x-axis (ms since epoch), e.g. the selected date range. Without it the axis fits the data and
   * markers; up to `FEW_POINTS` points with room either side, so one point sits in the middle.
   */
  readonly span = input<TimeSpan | undefined>(undefined);
  /** Lets the user drag across the chart to pick a time span (emitted by `spanSelect`). */
  readonly selectable = input(false);
  /** The span the user dragged across (only with `selectable`). */
  readonly spanSelect = output<TimeSpan>();

  protected readonly chart = signal<ECharts | null>(null);

  protected readonly descriptionId = `ui-ts-chart-desc-${TimeSeriesChart.nextId++}`;

  private readonly tokens = computed(() => [
    ...new Set([
      ...this.series().map((s) => s.colorToken),
      ...this.markers().flatMap((m) => (m.colorToken ? [m.colorToken] : [])),
    ]),
  ]);

  /**
   * Token colours, re-resolved after render whenever the theme or series change. After render,
   * because ThemeService switches the `dark` class in an effect; reading earlier gets old colours.
   */
  private readonly palette = signal<ChartPalette | null>(null);

  protected readonly options = computed(() => {
    const palette = this.palette();
    return palette
      ? buildTimeSeriesOption(
          this.series(),
          palette,
          this.markers(),
          this.span(),
          this.selectable(),
        )
      : {};
  });

  constructor() {
    afterRenderEffect(() => {
      this.theme.theme();
      this.palette.set(resolveChartPalette(this.document, this.tokens()));
    });
    // Dragging selects: switch the brush on after each new option (ngx-echarts replaces the whole option, which
    // switches it off). After a tick, because ngx-echarts sets the first option only after `chartInit`.
    afterRenderEffect(() => {
      const chart = this.chart();
      if (!chart || !this.selectable() || !Object.keys(this.options()).length) return;
      setTimeout(() => {
        if (chart.isDisposed()) return;
        chart.dispatchAction({
          type: 'takeGlobalCursor',
          key: 'brush',
          brushOption: { brushType: 'lineX', brushMode: 'single' },
        });
      });
    });
  }

  protected brushed(event: unknown): void {
    const span = brushedSpan(event);
    // Clear the drawn band: the page answers with a new span.
    this.chart()?.dispatchAction({ type: 'brush', areas: [] });
    if (span) this.spanSelect.emit(span);
  }
}

/** Shorter drags are taken as clicks, not as a span. */
const MIN_SELECTION = 60_000;

/** The time span of a finished x-axis brush, or undefined for none or a click (exported for tests). */
export function brushedSpan(event: unknown): TimeSpan | undefined {
  const areas = (event as { areas?: { coordRange?: unknown }[] } | null)?.areas ?? [];
  const range = areas[0]?.coordRange;
  if (!Array.isArray(range) || range.length !== 2) return undefined;
  const [a, b] = range.map(Number);
  if (!Number.isFinite(a) || !Number.isFinite(b)) return undefined;
  const span = { min: Math.round(Math.min(a, b)), max: Math.round(Math.max(a, b)) };
  return span.max - span.min >= MIN_SELECTION ? span : undefined;
}

/**
 * Without a span, up to this many distinct timestamps get half a step of room on either side: one point in the
 * middle, two at a quarter and three quarters, three evenly spread.
 */
export const FEW_POINTS = 3;
/** Up to this many points, a line or area series draws its points as dots (more would crowd the line). */
export const DOTS_UP_TO = 30;
/** Room either side of a single point (and its markers) when nothing else sets the width: 12 hours. */
const SINGLE_POINT_HALF_WIDTH = 12 * 60 * 60 * 1000;

/**
 * The x-axis bounds: the given span; else fitted to the points and markers, with room around a few points; else
 * none (ECharts fits the data).
 */
export function timeAxisBounds(
  series: readonly TimeSeries[],
  markers: readonly ChartMarker[] = [],
  span?: TimeSpan,
): TimeSpan | undefined {
  if (span) return span;
  const times = [...new Set(series.flatMap((s) => s.data.map(([t]) => t)))].sort((a, b) => a - b);
  if (!times.length) return undefined;
  const all = [...times, ...markers.map((m) => m.time)];
  const first = Math.min(...all);
  const last = Math.max(...all);
  if (times.length > FEW_POINTS) {
    // Only markers outside the data need bounds; else ECharts fits the data itself.
    return first < times[0] || last > times[times.length - 1]
      ? { min: first, max: last }
      : undefined;
  }
  if (times.length === 1) {
    // Centre the point; reach far enough to show every marker.
    const [t] = times;
    const half =
      Math.max(SINGLE_POINT_HALF_WIDTH, t - first, last - t) * (first < t || last > t ? 1.1 : 1);
    return { min: t - half, max: t + half };
  }
  const pad = (times[times.length - 1] - times[0]) / (times.length - 1) / 2;
  return { min: first - pad, max: last + pad };
}

/** Pure option builder (exported for tests). */
export function buildTimeSeriesOption(
  series: readonly TimeSeries[],
  palette: ChartPalette,
  markers: readonly ChartMarker[] = [],
  span?: TimeSpan,
  selectable = false,
): EChartsCoreOption {
  const axisLabel = { color: palette.muted, fontSize: 11 };
  const secondary = series.find((s) => s.secondaryAxis);
  const bounds = timeAxisBounds(series, markers, span);
  const few = new Set(series.flatMap((s) => s.data.map(([t]) => t))).size <= FEW_POINTS;
  const valueAxis = {
    type: 'value',
    axisLabel,
    nameTextStyle: { color: palette.muted, fontSize: 11 },
    splitLine: { lineStyle: { color: palette.border, type: 'dashed' } },
  };
  return {
    animation: false,
    // ECharts' own ARIA would overwrite our label; the component provides label + description.
    aria: { enabled: false },
    color: series.map((s) => palette.tokens[s.colorToken]),
    textStyle: { fontFamily: palette.fontFamily },
    grid: {
      left: 8,
      right: secondary ? 8 : 16,
      top: secondary || markers.length ? 52 : 40,
      bottom: 8,
      containLabel: true,
    },
    legend: {
      top: 0,
      left: 0,
      icon: 'roundRect',
      itemWidth: 12,
      itemHeight: 8,
      textStyle: { color: palette.foreground, fontSize: 12 },
    },
    tooltip: {
      trigger: 'axis',
      backgroundColor: palette.background,
      borderColor: palette.border,
      textStyle: { color: palette.foreground, fontSize: 12 },
      axisPointer: { type: 'line', lineStyle: { color: palette.border } },
      formatter: (params: unknown) => tooltipHtml(params),
    },
    // Drag across the chart to pick a span; the brush band is cleared once the page has it.
    ...(selectable
      ? {
          // ECharts always pairs a brush with a toolbox; hidden, as dragging is always on (`takeGlobalCursor`).
          toolbox: { show: false },
          brush: {
            xAxisIndex: 0,
            brushType: 'lineX',
            brushMode: 'single',
            transformable: false,
            removeOnClick: true,
            brushStyle: {
              color: palette.muted,
              opacity: 0.15,
              borderColor: palette.muted,
              borderWidth: 1,
            },
            outOfBrush: { colorAlpha: 0.4 },
          },
        }
      : {}),
    xAxis: {
      type: 'time',
      ...(bounds ? { min: bounds.min, max: bounds.max } : {}),
      axisLabel: { ...axisLabel, hideOverlap: true },
      axisLine: { lineStyle: { color: palette.border } },
      axisTick: { show: false },
      splitLine: { show: false },
    },
    yAxis: secondary
      ? [
          valueAxis,
          {
            ...valueAxis,
            name: secondary.axisName ?? secondary.name,
            minInterval: 1,
            alignTicks: true,
            splitLine: { show: false },
            axisLabel: { ...axisLabel, color: palette.tokens[secondary.colorToken] },
            nameTextStyle: { color: palette.tokens[secondary.colorToken], fontSize: 11 },
          },
        ]
      : valueAxis,
    series: series.map((s, i) => {
      const color = palette.tokens[s.colorToken];
      // Markers ride on the first series (ECharts draws mark lines per series).
      const markLine = i === 0 && markers.length ? markLineOption(markers, palette) : undefined;
      const yAxisIndex = s.secondaryAxis ? 1 : 0;
      if (s.kind === 'bar') {
        return {
          name: s.name,
          type: 'bar',
          yAxisIndex,
          data: s.data,
          // A few bars get a little more width, so a lone bar is easy to spot and hover.
          barMaxWidth: few ? 16 : 6,
          barMinWidth: 1,
          itemStyle: { color, borderRadius: [2, 2, 0, 0] },
          markLine,
        };
      }
      return {
        name: s.name,
        yAxisIndex,
        type: 'line',
        // Above bars, so a dot is never hidden behind a bar at the same time.
        z: 3,
        data: s.data,
        // Dots when sparse: a single point draws no line, so without a dot it would only show on hover.
        showSymbol: s.data.length <= DOTS_UP_TO,
        symbol: 'circle',
        symbolSize: s.data.length <= FEW_POINTS ? 8 : 5,
        sampling: 'lttb',
        lineStyle: { width: s.kind === 'area' ? 1.5 : 2, color },
        itemStyle: { color },
        areaStyle: s.kind === 'area' ? { color, opacity: 0.15 } : undefined,
        emphasis: { focus: 'series' },
        markLine,
      };
    }),
  };
}

/** Dashed vertical lines with a short label in a pill above each line (reference to a legend or list). */
function markLineOption(
  markers: readonly ChartMarker[],
  palette: ChartPalette,
): Record<string, unknown> {
  return {
    silent: true,
    symbol: ['none', 'none'],
    animation: false,
    data: markers.map((m) => {
      const color = (m.colorToken && palette.tokens[m.colorToken]) || palette.foreground;
      return {
        xAxis: m.time,
        lineStyle: { color, type: 'dashed', width: 1.25 },
        label: {
          show: true,
          formatter: m.label,
          position: 'end',
          distance: 4,
          color: palette.background,
          backgroundColor: color,
          borderRadius: 8,
          fontSize: 10,
          fontWeight: 600,
          padding: [2, 5],
        },
      };
    }),
  };
}

interface TooltipParam {
  axisValue?: number;
  marker?: string;
  seriesName?: string;
  value?: readonly [number, number];
}

function escapeHtml(text: string): string {
  return text.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}

/** Tooltip: readable local date/time header, then one row per series. */
function tooltipHtml(params: unknown): string {
  const rows = (Array.isArray(params) ? params : [params]) as TooltipParam[];
  const time = rows[0]?.axisValue ?? rows[0]?.value?.[0];
  const header =
    time === undefined
      ? ''
      : new Date(time).toLocaleString(undefined, {
          day: 'numeric',
          month: 'short',
          hour: '2-digit',
          minute: '2-digit',
        });
  const lines = rows.map(
    (r) =>
      `<div style="display:flex;gap:12px;justify-content:space-between"><span>${r.marker ?? ''}${escapeHtml(r.seriesName ?? '')}</span>` +
      `<strong>${(r.value?.[1] ?? 0).toLocaleString()}</strong></div>`,
  );
  return `<div style="margin-bottom:4px;opacity:.75">${escapeHtml(header)}</div>${lines.join('')}`;
}
