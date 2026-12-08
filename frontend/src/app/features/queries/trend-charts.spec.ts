import { TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { allRange, type DateRange, TimeSeriesChart } from 'ui';
import { type TrendChart, TrendCharts } from './trend-charts';

const HOUR = 60 * 60 * 1000;
const DAY = 24 * HOUR;
const now = new Date(Date.UTC(2026, 11, 8, 12));
const range: DateRange = {
  preset: 'last-7-days',
  from: new Date(now.getTime() - 7 * DAY),
  to: now,
};

/** The Query Overview's two charts, with a Run every `step` ms ending just before now. */
function charts(runs: number, step = 12 * HOUR): TrendChart[] {
  const times = Array.from({ length: runs }, (_, i) => now.getTime() - HOUR - i * step).reverse();
  return [
    {
      label: 'Volume per Run',
      description: `${runs} Runs`,
      series: [
        {
          name: 'Results',
          kind: 'area',
          colorToken: '--chart-3',
          data: times.map((t) => [t, 100] as const),
        },
      ],
    },
    {
      label: 'New Observables per Run',
      description: `${runs} Runs`,
      series: [
        {
          name: 'New Observables',
          kind: 'bar',
          colorToken: '--chart-2',
          data: times.map((t) => [t, 2] as const),
        },
      ],
    },
  ];
}

interface Option {
  xAxis: { min: number; max: number };
  series: Record<string, unknown>[];
}

describe('TrendCharts', () => {
  async function render(trend: TrendChart[], selected: DateRange = allRange(now)) {
    const fixture = TestBed.createComponent(TrendCharts);
    fixture.componentRef.setInput('range', selected);
    fixture.componentRef.setInput('showAll', true);
    fixture.componentRef.setInput('now', now);
    fixture.componentRef.setInput('charts', trend);
    await fixture.whenStable();
    // Colours resolve after the first render.
    await fixture.whenStable();
    const chartEls = fixture.debugElement.queryAll(By.directive(TimeSeriesChart));
    const options = chartEls.map(
      (d) => (d.componentInstance as TimeSeriesChart)['options']() as unknown as Option,
    );
    return { fixture, el: fixture.nativeElement as HTMLElement, options, chartEls };
  }

  it('centres the only Run on both charts with "All" and shows it as a dot', async () => {
    const { options } = await render(charts(1));
    expect(options).toHaveLength(2);
    const run = now.getTime() - HOUR;
    for (const option of options) {
      // Not at the right edge of the 7-day range: in the middle.
      expect((option.xAxis.min + option.xAxis.max) / 2).toBe(run);
    }
    expect(options[0].series[0]).toMatchObject({ showSymbol: true, symbolSize: 8 });
    expect(options[1].series[0]).toMatchObject({ type: 'bar', barMaxWidth: 16 });
  });

  it('spreads three Runs evenly with "All" and draws them as dots', async () => {
    const { options } = await render(charts(3));
    const [first, , last] = (options[0].series[0]['data'] as [number, number][]).map(([t]) => t);
    expect(options[0].xAxis).toMatchObject({ min: first - 6 * HOUR, max: last + 6 * HOUR });
    expect(options[0].series[0]).toMatchObject({ showSymbol: true });
  });

  it('applies a picked preset even to a single Run, so the buttons always do something', async () => {
    const { el, options } = await render(charts(1), range);
    expect(options[0].xAxis).toMatchObject({ min: range.from.getTime(), max: now.getTime() });
    // The single Run is still a large dot, at the right where it belongs in time.
    expect(options[0].series[0]).toMatchObject({ showSymbol: true, symbolSize: 8 });
    expect(el.querySelector('button[aria-label="All time"]')).not.toBeNull();
  });

  it('turns a drag across a chart into a custom range for every chart and the totals', async () => {
    const { fixture, chartEls } = await render(charts(14), range);
    const from = now.getTime() - 3 * DAY;
    const to = now.getTime() - DAY;
    chartEls[1].triggerEventHandler('spanSelect', { min: from, max: to });
    await fixture.whenStable();
    expect(fixture.componentInstance.range()).toEqual({
      preset: 'custom',
      from: new Date(from),
      to: new Date(to),
    });
    const el = fixture.nativeElement as HTMLElement;
    expect(el.textContent).toContain('Drag across a chart');
  });

  it('keeps the date range for many Runs, still with dots while sparse', async () => {
    const { options } = await render(charts(14), range);
    expect(options[0].xAxis).toMatchObject({ min: range.from.getTime(), max: now.getTime() });
    expect(options[0].series[0]).toMatchObject({ showSymbol: true, symbolSize: 5 });
  });

  it('shows the empty state without charts when there are no Runs', async () => {
    const { el, options } = await render(charts(0));
    expect(options).toHaveLength(0);
    expect(el.textContent).toContain('No data in this date range.');
  });
});
