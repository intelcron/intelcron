/**
 * Mock Unified view data: the distinct Observables across member Queries, each tagged with the
 * Connectors / Queries that found it. Deterministic per view id and member set.
 * Membership can be changed in memory (Add Query / Remove); a signal, so pages update.
 */
import { signal } from '@angular/core';
import { ALL_OBSERVABLE_TYPES, trackedTypes } from './tracked-types';
import {
  type AlertRuleType,
  getMockQueryDetail,
  type ObservableType,
  type MockAlertRule,
  MOCK_NOW,
  seededRandom,
} from './query-detail';
import {
  allMockUnifiedViews,
  type ConnectorId,
  findMockQuery,
  type MockFolder,
  type MockQuery,
  type MockUnifiedView,
} from './query-tree';

export interface UnifiedObservable {
  value: string;
  type: ObservableType;
  /** Distinct Connectors that found this Observable, in member order. */
  connectors: ConnectorId[];
  queryIds: string[];
  /** Member Query that saw this Observable first. */
  firstFoundBy: string;
  firstSeen: Date;
  lastSeen: Date;
}

export interface UnifiedViewAlert {
  id: string;
  type: Extract<AlertRuleType, 'new-hit' | 'asset-hit'>;
  firedAt: Date;
  summary: string;
  status: 'open' | 'acknowledged';
}

export interface MockUnifiedViewDetail {
  view: MockUnifiedView;
  /** Folders from the root down to the view. */
  folders: MockFolder[];
  queries: MockQuery[];
  observables: UnifiedObservable[];
  /** Latest Run of any member Query (a Unified view has no Runs of its own). */
  lastUpdated: Date | undefined;
  alerts: UnifiedViewAlert[];
  /** New hit and Asset hit only: a Unified view has no Runs, so no Volume change or Anomaly. */
  alertRules: MockAlertRule[];
}

/** A Unified view needs at least two member Queries. */
export const MIN_VIEW_MEMBERS = 2;

/** In-memory membership changes per view id (prototype; reset on reload). */
const memberOverrides = signal<Readonly<Record<string, readonly string[]>>>({});

/** Current member Query ids of a view (reactive: reads a signal). */
export function viewMemberIds(view: MockUnifiedView): readonly string[] {
  return memberOverrides()[view.id] ?? view.queryIds;
}

export function addViewMembers(viewId: string, queryIds: readonly string[]): void {
  const view = allMockUnifiedViews().find((v) => v.view.id === viewId)?.view;
  if (!view) return;
  const current = viewMemberIds(view);
  memberOverrides.update((all) => ({
    ...all,
    [viewId]: [...current, ...queryIds.filter((id) => !current.includes(id))],
  }));
}

export function removeViewMember(viewId: string, queryId: string): void {
  const view = allMockUnifiedViews().find((v) => v.view.id === viewId)?.view;
  if (!view) return;
  const current = viewMemberIds(view);
  if (current.length <= MIN_VIEW_MEMBERS) return;
  memberOverrides.update((all) => ({ ...all, [viewId]: current.filter((id) => id !== queryId) }));
}

/** For tests: back to the seeded membership. */
export function resetMockViewMembers(): void {
  memberOverrides.set({});
}

const cache = new Map<string, MockUnifiedViewDetail | undefined>();

export function getMockUnifiedViewDetail(id: string): MockUnifiedViewDetail | undefined {
  const found = allMockUnifiedViews().find((v) => v.view.id === id);
  if (!found) {
    return undefined;
  }
  const memberIds = viewMemberIds(found.view);
  const key = `${id}|${memberIds.join(',')}`;
  if (!cache.has(key)) {
    cache.set(key, build(found.view, found.folders, memberIds));
  }
  return cache.get(key);
}

function build(
  baseView: MockUnifiedView,
  folders: MockFolder[],
  memberIds: readonly string[],
): MockUnifiedViewDetail {
  const id = baseView.id;
  const view: MockUnifiedView = { ...baseView, queryIds: [...memberIds] };
  const rnd = seededRandom(id);
  // Share of a later member's Observables that an earlier member already found (mock overlap).
  const overlapChance = 0.2 + rnd() * 0.3;
  const queries = view.queryIds.flatMap((qid) => findMockQuery(qid)?.query ?? []);
  const observables: UnifiedObservable[] = [];
  const byKey = new Map<string, UnifiedObservable>();

  queries.forEach((query, index) => {
    for (const observable of getMockQueryDetail(query.id)?.observables ?? []) {
      // Merge into an earlier member's Observable of the same type, so some Observables are found by several Connectors.
      const candidates =
        index > 0
          ? observables.filter((u) => u.type === observable.type && !u.queryIds.includes(query.id))
          : [];
      const target =
        candidates.length && rnd() < overlapChance
          ? candidates[Math.floor(rnd() * candidates.length)]
          : undefined;
      if (target) {
        target.queryIds.push(query.id);
        if (!target.connectors.includes(query.connector)) target.connectors.push(query.connector);
        if (observable.firstSeen < target.firstSeen) {
          target.firstSeen = observable.firstSeen;
          target.firstFoundBy = query.id;
        }
        target.lastSeen = new Date(
          Math.max(target.lastSeen.getTime(), observable.lastSeen.getTime()),
        );
        continue;
      }
      const key = `${observable.type}|${observable.value.toLowerCase()}`;
      const existing = byKey.get(key);
      if (existing) {
        // Same Observable again (within this Query or found by another member): count each Query once.
        if (!existing.queryIds.includes(query.id)) {
          existing.queryIds.push(query.id);
          if (!existing.connectors.includes(query.connector))
            existing.connectors.push(query.connector);
        }
        continue;
      }
      const created: UnifiedObservable = {
        value: observable.value,
        type: observable.type,
        connectors: [query.connector],
        queryIds: [query.id],
        firstFoundBy: query.id,
        firstSeen: observable.firstSeen,
        lastSeen: observable.lastSeen,
      };
      byKey.set(key, created);
      observables.push(created);
    }
  });

  const lastRuns = queries.flatMap((q) => getMockQueryDetail(q.id)?.runs[0]?.startedAt ?? []);
  const sorted = observables.sort((a, b) => b.lastSeen.getTime() - a.lastSeen.getTime());
  const newest = [...observables].sort((a, b) => b.firstSeen.getTime() - a.firstSeen.getTime());
  const alerts: UnifiedViewAlert[] = [
    {
      id: `${id}-a1`,
      type: 'new-hit',
      firedAt: newest[0].firstSeen,
      summary: `${newest[0].value} seen for the first time across all member Queries`,
      status: 'open',
    },
    {
      id: `${id}-a2`,
      type: 'asset-hit',
      firedAt: newest[3].firstSeen,
      summary: `${newest[3].value} matches Asset 145.21.0.0/16`,
      status: rnd() > 0.5 ? 'open' : 'acknowledged',
    },
  ];
  const alertRules: MockAlertRule[] = [
    { type: 'new-hit', enabled: true, channels: ['Slack #cti-alerts'] },
    {
      type: 'asset-hit',
      enabled: true,
      assets: ['145.21.0.0/16', '*.overheid.nl'],
      channels: ['Email', 'Slack #soc-urgent'],
    },
  ];
  return {
    view,
    folders,
    queries,
    observables: sorted,
    lastUpdated: lastRuns.length
      ? new Date(Math.max(...lastRuns.map((d) => d.getTime())))
      : undefined,
    alerts,
    alertRules,
  };
}

/** % of distinct Observables found by more than one member Query. */
export function overlapPct(observables: readonly UnifiedObservable[]): number {
  return observables.length
    ? Math.round(
        (observables.filter((i) => i.queryIds.length > 1).length / observables.length) * 100,
      )
    : 0;
}

export interface MemberContribution {
  query: MockQuery;
  /** Distinct Observables this member found. */
  found: number;
  /** Of which no other member found. */
  unique: number;
}

/** Per member Query: how many of the view's Observables it found, and how many only it found. */
export function contributions(detail: MockUnifiedViewDetail): MemberContribution[] {
  return detail.queries.map((query) => {
    const mine = detail.observables.filter((i) => i.queryIds.includes(query.id));
    return {
      query,
      found: mine.length,
      unique: mine.filter((i) => i.queryIds.length === 1).length,
    };
  });
}

export interface ViewTrendPoint {
  /** Start of the day (ms). */
  day: number;
  /** Distinct Observables seen on that day (first seen ≤ day ≤ last seen). */
  distinct: number;
  /** Observables seen for the first time across all members on that day. */
  newObservables: number;
}

const DAY = 86_400_000;

/** Union of the member Queries' Tracked Observable types: what counts as new in the view (reactive). */
export function viewTrackedTypes(detail: MockUnifiedViewDetail): ObservableType[] {
  const union = new Set(detail.queries.flatMap((q) => trackedTypes(q)));
  return ALL_OBSERVABLE_TYPES.filter((t) => union.has(t));
}

/**
 * Daily trend of the view, oldest first, over the last `days` days up to `now`. `newObservables` counts only
 * `types` (default: all types).
 */
export function viewTrend(
  detail: MockUnifiedViewDetail,
  days = 60,
  now: Date = MOCK_NOW,
  types: readonly ObservableType[] = ALL_OBSERVABLE_TYPES,
): ViewTrendPoint[] {
  const end = Math.floor(now.getTime() / DAY) * DAY;
  return Array.from({ length: days }, (_, i) => {
    const day = end - (days - 1 - i) * DAY;
    const dayEnd = day + DAY;
    return {
      day,
      distinct: detail.observables.filter(
        (observable) =>
          observable.firstSeen.getTime() < dayEnd && observable.lastSeen.getTime() >= day,
      ).length,
      newObservables: detail.observables.filter(
        (observable) =>
          types.includes(observable.type) &&
          observable.firstSeen.getTime() >= day &&
          observable.firstSeen.getTime() < dayEnd,
      ).length,
    };
  });
}

/** Distinct Observables of `types` (default: all) first seen in the last `days` days. */
export function newObservablesSince(
  detail: MockUnifiedViewDetail,
  days: number,
  now: Date = MOCK_NOW,
  types: readonly ObservableType[] = ALL_OBSERVABLE_TYPES,
): number {
  const since = now.getTime() - days * DAY;
  return detail.observables.filter((i) => types.includes(i.type) && i.firstSeen.getTime() >= since)
    .length;
}
