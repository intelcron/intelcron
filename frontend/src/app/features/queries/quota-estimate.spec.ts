import { quotaAmount, quotaEstimate } from './quota-estimate';

const credits = { singular: 'query credit', plural: 'query credits', period: 'month' } as const;
const searches = { singular: 'search', plural: 'searches', period: 'day' } as const;

describe('quotaEstimate', () => {
  it('counts Shodan per month against the credits left', () => {
    const e = quotaEstimate({
      connector: 'shodan',
      unit: credits,
      pages: 3,
      runsPerMonth: 120,
      account: { used: 4_700, limit: 5_000 },
    });
    expect(e.perRun).toBe(3);
    expect(e.perPeriod).toBe(360);
    expect(e.account).toEqual({ used: 4_700, limit: 5_000, left: 300, sharePct: 7, over: true });
  });

  it('counts urlscan per day against the daily limit, whatever is used today', () => {
    const e = quotaEstimate({
      connector: 'urlscan',
      unit: searches,
      pages: 2,
      runsPerMonth: 180, // every 4 hours: 6 Runs a day
      account: { used: 990, limit: 1_000 },
    });
    expect(e.period).toBe('day');
    expect(e.runsPerPeriod).toBe(6);
    expect(e.perPeriod).toBe(12);
    expect(e.account).toEqual({ used: 990, limit: 1_000, left: 10, sharePct: 1, over: false });
    expect(
      quotaEstimate({
        connector: 'urlscan',
        unit: searches,
        pages: 100,
        runsPerMonth: 1_440,
        account: { used: 0, limit: 1_000 },
      }).account?.over,
    ).toBe(true);
  });

  it('counts Censys per month against the credits left', () => {
    const e = quotaEstimate({
      connector: 'censys',
      unit: credits,
      pages: 2,
      runsPerMonth: 180,
      balance: 6_086_920,
    });
    expect(e.perRun).toBe(2);
    expect(e.perPeriod).toBe(360);
    expect(e.balance).toEqual({ left: 6_086_920, sharePct: 0, over: false });
    expect(
      quotaEstimate({ connector: 'censys', unit: credits, pages: 1, runsPerMonth: 30, balance: 10 })
        .balance,
    ).toEqual({ left: 10, sharePct: 100, over: true });
  });

  it('counts VirusTotal per day: 1 API request per page, against the daily limit', () => {
    const requests = { singular: 'API request', plural: 'API requests', period: 'day' } as const;
    const e = quotaEstimate({
      connector: 'virustotal',
      unit: requests,
      pages: 3,
      runsPerMonth: 1_440,
      account: { used: 13_216, limit: 30_000 },
    });
    expect(e.perRun).toBe(3);
    expect(e.perPeriod).toBe(144);
    expect(e.account).toEqual({ used: 13_216, limit: 30_000, left: 16_784, sharePct: 0, over: false });
  });

  it('has no account without a limit', () => {
    expect(
      quotaEstimate({
        connector: 'shodan',
        unit: credits,
        pages: 1,
        runsPerMonth: 30,
        account: { used: 0, limit: 0 },
      }).account,
    ).toBeUndefined();
  });

  it('names amounts in the unit', () => {
    expect(quotaAmount(1, searches)).toBe('1 search');
    expect(quotaAmount(1_440, credits)).toBe('1,440 query credits');
  });
});
