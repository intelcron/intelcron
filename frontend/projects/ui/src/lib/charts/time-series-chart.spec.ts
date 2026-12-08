import { TestBed } from '@angular/core/testing';
import type { ChartPalette } from './chart-palette';
import {
  brushedSpan,
  buildTimeSeriesOption,
  DOTS_UP_TO,
  type TimeSeries,
  TimeSeriesChart,
  timeAxisBounds,
} from './time-series-chart';

const palette: ChartPalette = {
  foreground: 'rgb(10, 10, 10)',
  muted: 'rgb(100, 100, 100)',
  border: 'rgb(220, 220, 220)',
  background: 'rgb(255, 255, 255)',
  fontFamily: 'Inter',
  tokens: { '--chart-1': 'rgb(1, 1, 1)', '--chart-2': 'rgb(2, 2, 2)', '--chart-3': 'rgb(3, 3, 3)' },
};

const t0 = Date.UTC(2026, 10, 1);
const HOUR = 60 * 60 * 1000;
const DAY = 24 * HOUR;
const series: TimeSeries[] = [
  {
    name: 'Results',
    kind: 'area',
    colorToken: '--chart-3',
    data: [
      [t0, 100],
      [t0 + 1, 120],
    ],
  },
  {
    name: 'Unique Observables',
    kind: 'line',
    colorToken: '--chart-1',
    data: [
      [t0, 10],
      [t0 + 1, 12],
    ],
  },
  {
    name: 'New Observables',
    kind: 'bar',
    colorToken: '--chart-2',
    data: [
      [t0, 1],
      [t0 + 1, 0],
    ],
    secondaryAxis: true,
    axisName: 'New',
  },
];

type AnyOption = Record<string, unknown> & {
  series: Record<string, unknown>[];
  yAxis: Record<string, unknown>[];
};

describe('buildTimeSeriesOption', () => {
  it('maps area/line/bar series with token colours on a time axis', () => {
    const option = buildTimeSeriesOption(series, palette) as AnyOption;
    expect((option['xAxis'] as Record<string, unknown>)['type']).toBe('time');
    expect(option['color']).toEqual(['rgb(3, 3, 3)', 'rgb(1, 1, 1)', 'rgb(2, 2, 2)']);
    const [results, unique, newObservables] = option.series;
    expect(results).toMatchObject({
      type: 'line',
      areaStyle: { color: 'rgb(3, 3, 3)' },
      yAxisIndex: 0,
    });
    expect(unique).toMatchObject({ type: 'line', yAxisIndex: 0 });
    expect(unique['areaStyle']).toBeUndefined();
    expect(newObservables).toMatchObject({ type: 'bar', yAxisIndex: 1 });
  });

  it('adds a named right-hand axis only when a series asks for it', () => {
    const withSecondary = buildTimeSeriesOption(series, palette) as AnyOption;
    expect(withSecondary.yAxis).toHaveLength(2);
    expect(withSecondary.yAxis[1]).toMatchObject({ name: 'New', minInterval: 1 });

    const single = buildTimeSeriesOption(series.slice(0, 2), palette) as Record<string, unknown>;
    expect(Array.isArray(single['yAxis'])).toBe(false);
  });

  it('draws markers as labelled dashed vertical lines on the first series only', () => {
    const option = buildTimeSeriesOption(series, palette, [
      { time: t0 + 1, label: '2', colorToken: '--chart-1' },
      { time: t0, label: '1' },
    ]) as AnyOption;
    const markLine = option.series[0]['markLine'] as { data: Record<string, unknown>[] };
    expect(markLine.data).toHaveLength(2);
    expect(markLine.data[0]).toMatchObject({
      xAxis: t0 + 1,
      lineStyle: { type: 'dashed', color: 'rgb(1, 1, 1)' },
      label: { formatter: '2', position: 'end', backgroundColor: 'rgb(1, 1, 1)' },
    });
    // Without a token, markers use the foreground colour.
    expect(markLine.data[1]).toMatchObject({ lineStyle: { color: 'rgb(10, 10, 10)' } });
    expect(option.series[1]['markLine']).toBeUndefined();
    expect(
      (buildTimeSeriesOption(series, palette) as AnyOption).series[0]['markLine'],
    ).toBeUndefined();
  });

  it('fits the x-axis to the data, or to a given span (so markers after the last point show)', () => {
    const many: TimeSeries[] = [
      { ...series[0], data: [0, 1, 2, 3].map((i) => [t0 + i * HOUR, i] as const) },
    ];
    const fitted = buildTimeSeriesOption(many, palette) as Record<string, Record<string, unknown>>;
    expect(fitted['xAxis']['min']).toBeUndefined();
    const spanned = buildTimeSeriesOption(many, palette, [], { min: 1, max: 9 }) as Record<
      string,
      Record<string, unknown>
    >;
    expect(spanned['xAxis']['min']).toBe(1);
    expect(spanned['xAxis']['max']).toBe(9);
    // Without a span, markers outside the data widen the fitted axis.
    expect(timeAxisBounds(many, [{ time: t0 - DAY, label: '1' }])).toEqual({
      min: t0 - DAY,
      max: t0 + 3 * HOUR,
    });
  });

  it('centres a single point without a span and draws it as a visible dot', () => {
    const one: TimeSeries[] = [
      { name: 'Results', kind: 'area', colorToken: '--chart-3', data: [[t0, 42]] },
      { name: 'New Observables', kind: 'bar', colorToken: '--chart-2', data: [[t0, 3]] },
    ];
    const option = buildTimeSeriesOption(one, palette) as AnyOption;
    const xAxis = option['xAxis'] as { min: number; max: number };
    expect((xAxis.min + xAxis.max) / 2).toBe(t0);
    expect(xAxis.max - xAxis.min).toBe(DAY);
    expect(option.series[0]).toMatchObject({ showSymbol: true, symbol: 'circle', symbolSize: 8 });
    expect(option.series[0]['itemStyle']).toEqual({ color: 'rgb(3, 3, 3)' });
    expect(option.series[1]).toMatchObject({ type: 'bar', barMaxWidth: 16 });
    // The axis-triggered tooltip stays on.
    expect(option['tooltip']).toMatchObject({ trigger: 'axis' });

    // A given span (a picked date range) always wins: one point then sits where it is in time.
    const spanned = buildTimeSeriesOption(one, palette, [], { min: t0 - 30 * DAY, max: t0 });
    expect(spanned['xAxis']).toMatchObject({ min: t0 - 30 * DAY, max: t0 });
    expect((spanned as AnyOption).series[0]).toMatchObject({ showSymbol: true, symbolSize: 8 });
  });

  it('keeps markers in view around a single point, still centred on it', () => {
    const bounds = timeAxisBounds(
      [{ name: 'Results', kind: 'line', colorToken: '--chart-1', data: [[t0, 1]] }],
      [{ time: t0 - 3 * DAY, label: '1' }],
    );
    const { min = NaN, max = NaN } = bounds ?? {};
    expect((min + max) / 2).toBe(t0);
    expect(min).toBeLessThan(t0 - 3 * DAY);
  });

  it('spreads two or three points evenly, with half a step either side', () => {
    const line = (times: number[]): TimeSeries[] => [
      { name: 'Results', kind: 'line', colorToken: '--chart-1', data: times.map((t) => [t, 1]) },
    ];
    const span = { min: t0 - 30 * DAY, max: t0 + 2 * HOUR };
    expect(timeAxisBounds(line([t0, t0 + HOUR]))).toEqual({
      min: t0 - HOUR / 2,
      max: t0 + HOUR + HOUR / 2,
    });
    expect(timeAxisBounds(line([t0, t0 + HOUR, t0 + 2 * HOUR]))).toEqual({
      min: t0 - HOUR / 2,
      max: t0 + 2 * HOUR + HOUR / 2,
    });
    // A marker outside the points widens the axis to include it.
    expect(timeAxisBounds(line([t0, t0 + HOUR]), [{ time: t0 + 5 * HOUR, label: '1' }])).toEqual({
      min: t0 - HOUR / 2,
      max: t0 + 5 * HOUR + HOUR / 2,
    });
    // A span always wins, also over a few points.
    expect(timeAxisBounds(line([t0, t0 + HOUR]), [], span)).toBe(span);
    expect(timeAxisBounds(line([]))).toBeUndefined();
  });

  it('draws dots for sparse lines and hides them on dense ones', () => {
    const line = (n: number): TimeSeries[] => [
      {
        name: 'Results',
        kind: 'line',
        colorToken: '--chart-1',
        data: Array.from({ length: n }, (_, i) => [t0 + i * HOUR, i] as const),
      },
    ];
    const symbols = (n: number) => (buildTimeSeriesOption(line(n), palette) as AnyOption).series[0];
    expect(symbols(3)).toMatchObject({ showSymbol: true, symbolSize: 8 });
    expect(symbols(DOTS_UP_TO)).toMatchObject({ showSymbol: true, symbolSize: 5 });
    expect(symbols(DOTS_UP_TO + 1)).toMatchObject({ showSymbol: false });
    expect(
      (buildTimeSeriesOption(line(DOTS_UP_TO), palette) as AnyOption)['xAxis'],
    ).not.toHaveProperty('min');
  });

  it('lets the user drag across the x-axis only when selectable (no scroll zoom)', () => {
    const plain = buildTimeSeriesOption(series, palette) as AnyOption;
    expect(plain['brush']).toBeUndefined();
    expect(plain['dataZoom']).toBeUndefined();
    const selectable = buildTimeSeriesOption(series, palette, [], undefined, true) as AnyOption;
    expect(selectable['brush']).toMatchObject({
      xAxisIndex: 0,
      brushType: 'lineX',
      brushMode: 'single',
      brushStyle: { color: 'rgb(100, 100, 100)' },
    });
  });

  it('reads the dragged span from a brush end, ignoring clicks and empty brushes', () => {
    expect(brushedSpan({ areas: [{ coordRange: [t0 + DAY, t0 + 0.4] }] })).toEqual({
      min: t0,
      max: t0 + DAY,
    });
    expect(brushedSpan({ areas: [{ coordRange: [t0, t0 + 1000] }] })).toBeUndefined();
    expect(brushedSpan({ areas: [] })).toBeUndefined();
    expect(brushedSpan(null)).toBeUndefined();
    expect(brushedSpan({ areas: [{ coordRange: ['x', 1] }] })).toBeUndefined();
  });

  it('leaves accessibility to the component (ECharts ARIA off) and uses the page font', () => {
    const option = buildTimeSeriesOption(series, palette) as AnyOption;
    expect(option['aria']).toEqual({ enabled: false });
    expect(option['textStyle']).toEqual({ fontFamily: 'Inter' });
  });
});

describe('TimeSeriesChart', () => {
  it('renders an accessible figure with name and text alternative', async () => {
    const fixture = TestBed.createComponent(TimeSeriesChart);
    fixture.componentRef.setInput('series', series);
    fixture.componentRef.setInput('label', 'Observables per Run');
    fixture.componentRef.setInput('description', '2 Runs, 220 Results');
    await fixture.whenStable();

    const el = fixture.nativeElement as HTMLElement;
    expect(el.querySelector('[echarts]')?.getAttribute('aria-hidden')).toBe('true');
    const chart = el.querySelector('[role="img"]');
    expect(chart?.getAttribute('aria-label')).toBe('Observables per Run');
    const descId = chart?.getAttribute('aria-describedby') ?? '';
    expect(el.querySelector(`#${descId}`)?.textContent).toBe('2 Runs, 220 Results');
  });
});
