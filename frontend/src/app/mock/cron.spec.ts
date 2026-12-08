import { cronRunsIn, isSpread, nextCronRuns, parseCron } from './cron';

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

  it('accepts H, counting Runs as the server does before a Query has an id', () => {
    expect(cronRunsIn(parse('H/30 * * * *'), NOW)).toBe(30 * 24 * 2);
    expect(cronRunsIn(parse('H H/4 * * *'), NOW)).toBe(30 * 6);
    expect(cronRunsIn(parse('H H * * *'), NOW)).toBe(30);
    expect(parseCron('H(0-29)/15 H(1-5) * * *').ok).toBe(true);
    expect(isSpread('H H/4 * * *')).toBe(true);
    expect(isSpread('0 */4 * * *')).toBe(false);
  });

  it('rejects H forms the server rejects', () => {
    for (const [expr, error] of [
      ['H/90 * * * *', 'larger than minute allows (at most 60)'],
      ['H(0-9)/20 * * * *', 'at most 10'],
      ['H(5) * * * *', 'use H, H/n, H(a-b) or H(a-b)/n'],
      ['Hx * * * *', 'use H, H/n, H(a-b) or H(a-b)/n'],
      ['0 H(20-30) * * *', 'Hour must be between 0 and 23.'],
    ]) {
      expect(parseCron(expr)).toEqual({ ok: false, error: expect.stringContaining(error) });
    }
  });
});
