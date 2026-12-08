import { cronRunsIn, nextCronRuns, parseCron } from './cron';

const NOW = new Date('2026-11-20T12:00:00Z'); // a Friday

const parse = (expr: string) => {
  const r = parseCron(expr);
  if (!r.ok) throw new Error(r.error);
  return r.cron;
};

describe('CRON (custom Schedule)', () => {
  it('needs exactly 5 valid fields', () => {
    expect(parseCron('*/2 * * *')).toEqual({
      ok: false,
      error: expect.stringContaining('this one has 4'),
    });
    expect(parseCron('60 * * * *')).toEqual({
      ok: false,
      error: 'Minute must be between 0 and 59.',
    });
    expect(parseCron('*/0 * * * *').ok).toBe(false);
    expect(parseCron('x * * * *').ok).toBe(false);
    expect(parseCron('0,30 6-18/2 1 */3 1-5').ok).toBe(true);
  });

  it('counts Runs over 30 days', () => {
    expect(cronRunsIn(parse('*/2 * * * *'), NOW)).toBe(30 * 24 * 30);
    expect(cronRunsIn(parse('0 * * * *'), NOW)).toBe(30 * 24);
    expect(cronRunsIn(parse('0 6 * * 1-5'), NOW)).toBe(21);
  });

  it('lists the next Run times (UTC)', () => {
    expect(nextCronRuns(parse('*/2 * * * *'), NOW, 2).map((d) => d.toISOString())).toEqual([
      '2026-11-20T12:02:00.000Z',
      '2026-11-20T12:04:00.000Z',
    ]);
    // Friday noon → next weekday 06:00 is Monday.
    expect(nextCronRuns(parse('0 6 * * 1-5'), NOW, 1)[0].toISOString()).toBe(
      '2026-11-23T06:00:00.000Z',
    );
  });

  it('matches day of month OR day of week when both are restricted', () => {
    // 1st of the month or any Sunday, at 00:00: Nov 22, Nov 29, Dec 1, Dec 6, …
    const next = nextCronRuns(parse('0 0 1 * 0'), NOW, 3).map((d) => d.toISOString().slice(0, 10));
    expect(next).toEqual(['2026-11-22', '2026-11-29', '2026-12-01']);
  });
});
