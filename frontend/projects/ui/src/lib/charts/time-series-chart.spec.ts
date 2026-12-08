import { TestBed } from '@angular/core/testing';
import type { ChartPalette } from './chart-palette';
import { buildTimeSeriesOption, type TimeSeries, TimeSeriesChart } from './time-series-chart';

const palette: ChartPalette = {
  foreground: 'rgb(10, 10, 10)',
  muted: 'rgb(100, 100, 100)',
  border: 'rgb(220, 220, 220)',
  background: 'rgb(255, 255, 255)',
  fontFamily: 'Inter',
  tokens: { '--chart-1': 'rgb(1, 1, 1)', '--chart-2': 'rgb(2, 2, 2)', '--chart-3': 'rgb(3, 3, 3)' },
};

const t0 = Date.UTC(2026, 10, 1);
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
    const fitted = buildTimeSeriesOption(series, palette) as Record<
      string,
      Record<string, unknown>
    >;
    expect(fitted['xAxis']['min']).toBeUndefined();
    const spanned = buildTimeSeriesOption(series, palette, [], { min: 1, max: 9 }) as Record<
      string,
      Record<string, unknown>
    >;
    expect(spanned['xAxis']['min']).toBe(1);
    expect(spanned['xAxis']['max']).toBe(9);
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
