import { DOCUMENT } from '@angular/common';
import {
  afterRenderEffect,
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  signal,
} from '@angular/core';
import type { EChartsCoreOption } from 'echarts/core';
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

/**
 * Time-series chart (line, area and bar series on one time axis, optional right-hand axis), built on ECharts via
 * ngx-echarts (ADR-0003). Optional `markers` draw labelled vertical lines (e.g. events). Colours come from design tokens and follow light/dark mode.
 * Accessible name via `label`; `description` is the text alternative for screen readers.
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
   * Time span of the x-axis (ms since epoch). Without it the axis fits the data, so a marker after the last
   * point (e.g. an event since the last Run) would not show.
   */
  readonly span = input<{ min: number; max: number } | undefined>(undefined);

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
      ? buildTimeSeriesOption(this.series(), palette, this.markers(), this.span())
      : {};
  });

  constructor() {
    afterRenderEffect(() => {
      this.theme.theme();
      this.palette.set(resolveChartPalette(this.document, this.tokens()));
    });
  }
}

/** Pure option builder (exported for tests). */
export function buildTimeSeriesOption(
  series: readonly TimeSeries[],
  palette: ChartPalette,
  markers: readonly ChartMarker[] = [],
  span?: { min: number; max: number },
): EChartsCoreOption {
  const axisLabel = { color: palette.muted, fontSize: 11 };
  const secondary = series.find((s) => s.secondaryAxis);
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
    dataZoom: [{ type: 'inside', filterMode: 'none' }],
    xAxis: {
      type: 'time',
      ...(span ? { min: span.min, max: span.max } : {}),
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
          barMaxWidth: 6,
          barMinWidth: 1,
          itemStyle: { color, borderRadius: [2, 2, 0, 0] },
          markLine,
        };
      }
      return {
        name: s.name,
        yAxisIndex,
        type: 'line',
        data: s.data,
        showSymbol: false,
        symbolSize: 5,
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
