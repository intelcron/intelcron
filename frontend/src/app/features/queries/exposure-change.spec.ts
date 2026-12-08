import type { MockRun } from '../../mock/query-detail';
import { exposureChange } from './exposure-change';

const DAY = 86_400_000;
const at = new Date('2026-11-10T12:00:00Z');
const run = (
  offsetDays: number,
  results: number,
  status: MockRun['status'] = 'succeeded',
): MockRun => ({
  id: `r${offsetDays}`,
  startedAt: new Date(at.getTime() + offsetDays * DAY),
  durationMs: 1000,
  status,
  results,
  unique: 1,
  new: 0,
  newByType: {},
  uniqueIps: 1,
  quotaUsed: 1,
});

describe('exposureChange', () => {
  it('compares average Results in the 7 days before and after an event', () => {
    const runs = [run(-8, 999), run(-3, 100), run(-1, 80), run(1, 50), run(2, 40), run(9, 999)];
    expect(exposureChange(runs, at)).toEqual({ before: 90, after: 45, pct: -50 });
  });

  it('ignores failed Runs', () => {
    const runs = [run(-1, 100), run(-2, 0, 'failed'), run(1, 150)];
    expect(exposureChange(runs, at)?.pct).toBe(50);
  });

  it('returns null when a window has no Runs (e.g. an event from today)', () => {
    expect(exposureChange([run(-1, 100)], at)).toBeNull();
    expect(exposureChange([run(1, 100)], at)).toBeNull();
  });
});
