import { TestBed } from '@angular/core/testing';
import type { Run } from '../../data-access/queries-api';
import { QueryRunsList } from './query-runs-list';
import { localUtcTime } from './local-utc-time';

const run = (over: Partial<Run>): Run => ({
  id: 'r1',
  scheduledFor: '2026-11-27T10:00:00Z',
  status: 'succeeded',
  startedAt: '2026-11-27T10:00:02Z',
  finishedAt: '2026-11-27T10:00:09Z',
  pagesDone: 2,
  results: 150,
  totalAvailable: 1250,
  capped: true,
  partial: false,
  quotaUsed: 2,
  failedPage: null,
  errorReason: null,
  uniqueObservables: 1234,
  newObservables: 17,
  trigger: 'schedule',
  ...over,
});

describe('QueryRunsList', () => {
  it('shows Observable counts for complete Runs and a dash for others', async () => {
    const fixture = TestBed.createComponent(QueryRunsList);
    fixture.componentRef.setInput('runs', [
      run({}),
      run({
        id: 'r2',
        status: 'failed',
        partial: true,
        capped: false,
        totalAvailable: null,
        uniqueObservables: 0,
        newObservables: 0,
        errorReason: 'page 2: Shodan is unreachable (5 attempts)',
      }),
    ]);
    await fixture.whenStable();
    const rows = [...(fixture.nativeElement as HTMLElement).querySelectorAll('tbody tr')].map(
      (tr) =>
        [...tr.querySelectorAll('td')].map((td) => td.textContent?.replace(/\s+/g, ' ').trim()),
    );
    expect(rows[0][2]).toMatch(/^150 of 1,250\s*Capped$/);
    expect([...rows[0].slice(0, 2), ...rows[0].slice(3)]).toEqual([
      localUtcTime('2026-11-27T10:00:00Z'),
      'Succeeded',
      '1,234',
      '17',
      '2',
      '2',
      '7.0 s',
      '',
    ]);
    expect(rows[1].slice(1, 5)).toEqual(['Failed (partial)', '150', '–', '–']);
    expect(rows[1][8]).toBe('');
  });

  it('shows Details as an info icon whose tooltip has the reason, and no icon without one', async () => {
    const fixture = TestBed.createComponent(QueryRunsList);
    const reason = 'page 2: Shodan is unreachable (5 attempts)';
    fixture.componentRef.setInput('runs', [
      run({}),
      run({ id: 'r2', status: 'failed', errorReason: reason }),
    ]);
    await fixture.whenStable();
    const details = [...(fixture.nativeElement as HTMLElement).querySelectorAll('tbody tr')].map(
      (tr) => tr.querySelectorAll('td')[8],
    );
    expect(details[0].querySelector('button')).toBeNull();
    const info = details[1].querySelector('button');
    expect(info?.getAttribute('aria-label')).toBe('Details');

    info?.dispatchEvent(new FocusEvent('focus'));
    await new Promise((resolve) => setTimeout(resolve));
    await fixture.whenStable();
    const tooltip = document.querySelector('[role="tooltip"]');
    expect(tooltip?.textContent).toContain(reason);
    expect(info?.getAttribute('aria-describedby')).toBe(tooltip?.id);
    tooltip?.remove();
  });
});
