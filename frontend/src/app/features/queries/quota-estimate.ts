import type { Connector } from '../../data-access/connectors-api';

type ConnectorId = Connector['id'];
type QuotaUnit = Connector['quotaUnit'];

/**
 * What one page of up to 100 Results costs, in the Connector's quota unit, where it is known (roadmap item 1d):
 * Shodan 1 query credit per 100 Results (docs/PRODUCT.md, Max results), urlscan 1 search, Censys 1 credit and
 * VirusTotal 1 API request per search call (measured 2026-12-09). A Connector without an entry shows "not available
 * yet".
 */
export const PAGE_COST: Partial<Record<ConnectorId, number>> = { shodan: 1, urlscan: 1, censys: 1, virustotal: 1 };

/** The platform's usage of the key a Query would use, from the key check (no quota spent). */
export interface QuotaAccount {
  used: number;
  limit: number;
}

export interface QuotaEstimateInput {
  connector: ConnectorId;
  unit: QuotaUnit;
  /** Pages of 100 Results per Run (from Max results). */
  pages: number;
  runsPerMonth: number;
  account?: QuotaAccount;
  /** Credits left, on a platform that sells credits instead of a limit per period (Censys). */
  balance?: number;
}

/** The quota estimate of a Query in the period its platform limits (a month for Shodan, a day for urlscan). */
export interface QuotaEstimate {
  unit: QuotaUnit;
  period: QuotaUnit['period'];
  /** Cost per Run and per period, or null when the Connector's cost is not known yet. */
  perRun: number | null;
  perPeriod: number | null;
  /** Runs in the period (a month, or a day as an average of the month). */
  runsPerPeriod: number;
  account?: QuotaAccount & {
    /** What is left this period. */
    left: number;
    /** The estimate's share of the period's limit, 0–100. */
    sharePct: number;
    /**
     * The estimate does not fit: more than is left this month, or more than the daily limit (a day starts over,
     * so a daily Query is measured against the whole limit).
     */
    over: boolean;
  };
  /** Against the credits left (Censys): the estimate's share of them, and whether it is more. */
  balance?: { left: number; sharePct: number; over: boolean };
}

export function quotaEstimate(input: QuotaEstimateInput): QuotaEstimate {
  const period = input.unit.period;
  const runsPerPeriod = period === 'day' ? input.runsPerMonth / 30 : input.runsPerMonth;
  const cost = PAGE_COST[input.connector];
  if (cost === undefined) {
    return { unit: input.unit, period, perRun: null, perPeriod: null, runsPerPeriod };
  }
  const perRun = cost * input.pages;
  const perPeriod = Math.round(perRun * runsPerPeriod);
  const estimate: QuotaEstimate = { unit: input.unit, period, perRun, perPeriod, runsPerPeriod };
  const a = input.account;
  if (a && a.limit > 0) {
    const left = Math.max(0, a.limit - a.used);
    estimate.account = {
      ...a,
      left,
      sharePct: Math.min(100, Math.round((perPeriod / a.limit) * 100)),
      over: period === 'day' ? perPeriod > a.limit : perPeriod > left,
    };
  }
  if (input.balance !== undefined) {
    const left = Math.max(0, input.balance);
    estimate.balance = {
      left,
      sharePct: left > 0 ? Math.min(100, Math.round((perPeriod / left) * 100)) : 100,
      over: perPeriod > left,
    };
  }
  return estimate;
}

/** "1 query credit", "1,440 searches". */
export function quotaAmount(amount: number, unit: QuotaUnit): string {
  return `${amount.toLocaleString('en')} ${amount === 1 ? unit.singular : unit.plural}`;
}
