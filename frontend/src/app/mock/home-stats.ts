/** Mock stats for the Home page, derived from the mock Queries, Runs and Alerts. */
import { MOCK_CURRENT_USER } from './current-user';
import { getMockQueryDetail, MOCK_NOW } from './query-detail';
import { allMockQueries } from './query-tree';
import { MOCK_QUOTA_BUDGET } from './test-search';
import { trackedTypes } from './tracked-types';
import { newObservablesWithoutFp } from './false-positives';

const DAY = 86_400_000;

export interface HomeStats {
  queries: { total: number; active: number };
  newObservables24h: number;
  openAlerts: { total: number; last24h: number };
  quota: { used: number; budget: number };
}

export function mockHomeStats(now: Date = MOCK_NOW): HomeStats {
  const since = now.getTime() - DAY;
  const monthStart = new Date(now.getFullYear(), now.getMonth(), 1).getTime();
  const queries = allMockQueries().map(({ query }) => ({
    query,
    detail: getMockQueryDetail(query.id),
  }));

  let newObservables24h = 0;
  let openAlerts = 0;
  let openAlerts24h = 0;
  let quotaUsed = 0;
  for (const { query, detail } of queries) {
    const newOf = detail ? newObservablesWithoutFp(detail, trackedTypes(query)) : () => 0;
    for (const run of detail?.runs ?? []) {
      const t = run.startedAt.getTime();
      if (t >= since) newObservables24h += newOf(run);
      // Quota budget is per User: count the signed-in user's own Queries this month.
      if (t >= monthStart && query.author === MOCK_CURRENT_USER.username)
        quotaUsed += run.quotaUsed;
    }
    for (const alert of detail?.alerts ?? []) {
      if (alert.status === 'open') {
        openAlerts++;
        if (alert.firedAt.getTime() >= since) openAlerts24h++;
      }
    }
  }

  return {
    queries: {
      total: queries.length,
      active: queries.filter((q) => q.query.status === 'active').length,
    },
    newObservables24h,
    openAlerts: { total: openAlerts, last24h: openAlerts24h },
    quota: { used: quotaUsed, budget: MOCK_QUOTA_BUDGET },
  };
}
