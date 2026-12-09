/**
 * Mock quota estimates and a basic query syntax check for Create Query (Test search itself uses the API).
 * Numbers are illustrative per Connector, not real platform pricing.
 */
import { scheduleHours } from './query-detail';
import type { ConnectorId } from './query-tree';

export interface QuotaUnit {
  /** Singular / plural unit name, e.g. "query credit". */
  singular: string;
  plural: string;
  /** What the platform limit is, e.g. "per month" or "per day". */
  period: 'month' | 'day';
}

export const QUOTA_UNITS: Record<ConnectorId, QuotaUnit> = {
  shodan: { singular: 'query credit', plural: 'query credits', period: 'month' },
  censys: { singular: 'query credit', plural: 'query credits', period: 'month' },
  urlscan: { singular: 'search', plural: 'searches', period: 'day' },
  virustotal: { singular: 'API request', plural: 'API requests', period: 'day' },
};

/** Example query per Connector, shown as placeholder. */
export const QUERY_EXAMPLES: Record<ConnectorId, string> = {
  shodan: 'http.title:"Danfoss" "AK-SM" country:NL',
  censys: 'services.http.response.html_title: "Danfoss" and location.country_code: "NL"',
  urlscan: 'page.title:"DigiD" AND NOT page.domain:digid.nl',
  virustotal: 'engines:asyncrat type:peexe fs:2026-11-01+',
};

export interface QuotaEstimate {
  amount: number;
  unit: QuotaUnit;
}

export const formatQuota = (q: QuotaEstimate): string =>
  `${q.amount.toLocaleString()} ${q.amount === 1 ? q.unit.singular : q.unit.plural}`;

/** Cost of one execution (Test search or Run): the first page of Results = 1 unit on every Connector (mock). */
export function estimateRunCost(connector: ConnectorId): QuotaEstimate {
  return { amount: 1, unit: QUOTA_UNITS[connector] };
}

/** Monthly cost of a saved Query: cost per Run × Runs per month (30 days). */
export function estimateMonthlyCost(
  connector: ConnectorId,
  schedule: string,
): QuotaEstimate & { runsPerMonth: number } {
  const runsPerMonth = Math.round((30 * 24) / scheduleHours(schedule));
  const perRun = estimateRunCost(connector).amount;
  return { amount: perRun * runsPerMonth, unit: QUOTA_UNITS[connector], runsPerMonth };
}

export const SCHEDULE_OPTIONS = [
  'Every 30 minutes',
  'Hourly',
  'Every 2 hours',
  'Every 4 hours',
  'Every 6 hours',
  'Every 8 hours',
  'Every 12 hours',
  'Daily',
  'Weekly',
] as const;

/** Signed-in user's monthly Quota budget (mock, set by an Admin), in Shodan/Censys query credits. */
export const MOCK_QUOTA_BUDGET = 5_000;

/** Basic mock syntax check: balanced quotes and parentheses. Returns an error message or null. */
export function checkSyntax(query: string): string | null {
  if (!query.trim()) {
    return 'Enter a query.';
  }
  if ((query.match(/"/g) ?? []).length % 2 !== 0) {
    return 'Syntax error: unbalanced double quote.';
  }
  let depth = 0;
  for (const ch of query) {
    depth += ch === '(' ? 1 : ch === ')' ? -1 : 0;
    if (depth < 0) break;
  }
  return depth === 0 ? null : 'Syntax error: unbalanced parenthesis.';
}
