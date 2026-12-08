/**
 * False positives (docs/PRODUCT.md): a User's mark that an Observable is not a real hit, for one Query or the whole
 * Organization. Prototype store in memory (a signal, so lists, charts and counts update), seeded lazily for
 * the Danfoss demo.
 */
import { signal } from '@angular/core';
import { MOCK_CURRENT_USER } from './current-user';
import { observableKey, mockOrgObservables } from './org-observables';
import {
  getMockQueryDetail,
  type ObservableType,
  MOCK_NOW,
  type MockQueryDetail,
  type MockRun,
} from './query-detail';

export type FalsePositiveReason = 'honeypot' | 'own-infra' | 'cdn' | 'not-target' | 'other';
export type FalsePositiveScope = 'query' | 'org';

export const FP_REASON_LABELS: Record<FalsePositiveReason, string> = {
  honeypot: 'Honeypot / sinkhole',
  'own-infra': 'Our own infrastructure',
  cdn: 'CDN / shared hosting',
  'not-target': 'Not the targeted product',
  other: 'Other',
};

export interface FalsePositiveMark {
  /** `observableKey(type, value)`. */
  key: string;
  scope: FalsePositiveScope;
  /** Query scope only. */
  queryId?: string;
  reason: FalsePositiveReason;
  note?: string;
  by: string;
  at: Date;
}

/** Hide (default), Include, or Only false positives: the filter on Observable lists. */
export type FpFilter = 'hide' | 'include' | 'only';

export const FP_FILTER_LABELS: Record<FpFilter, string> = {
  hide: 'Hide',
  include: 'Include',
  only: 'Only false positives',
};

interface ObservableRef {
  type: ObservableType;
  value: string;
}

const DAY = 86_400_000;
const DEMO_QUERY = 'q-danfoss-shodan';

let seedCache: FalsePositiveMark[] | null = null;

/** Demo marks: an Organization-wide honeypot found by several Queries, and two Query-only marks. */
function seed(): FalsePositiveMark[] {
  if (seedCache) return seedCache;
  const marks: FalsePositiveMark[] = [];
  const shared = mockOrgObservables().find(
    (i) =>
      i.type === 'ip' &&
      i.sightings.length >= 2 &&
      i.sightings.some((s) => s.query.id === DEMO_QUERY),
  );
  if (shared) {
    marks.push({
      key: shared.key,
      scope: 'org',
      reason: 'honeypot',
      note: 'Known research honeypot (GreyNoise tag).',
      by: 'mvisser',
      at: new Date(MOCK_NOW.getTime() - 9 * DAY),
    });
  }
  const observables = (getMockQueryDetail(DEMO_QUERY)?.observables ?? []).filter(
    (i) => observableKey(i.type, i.value) !== shared?.key,
  );
  const ip = observables.filter((i) => i.type === 'ip');
  const domain = observables.find((i) => i.type === 'domain');
  if (ip[2]) {
    marks.push({
      key: observableKey('ip', ip[2].value),
      scope: 'query',
      queryId: DEMO_QUERY,
      reason: 'not-target',
      note: 'Banner matches "Danfoss" but it is a Danfoss drive (VLT), not an AK-SM controller.',
      by: 'jdoe',
      at: new Date(MOCK_NOW.getTime() - 3 * DAY),
    });
  }
  if (domain) {
    marks.push({
      key: observableKey('domain', domain.value),
      scope: 'query',
      queryId: DEMO_QUERY,
      reason: 'cdn',
      by: 'jdoe',
      at: new Date(MOCK_NOW.getTime() - 2 * DAY),
    });
  }
  seedCache = marks;
  return marks;
}

/** `null` = the seeded marks (computed lazily, avoiding module cycles). */
const store = signal<readonly FalsePositiveMark[] | null>(null);

/** All marks (reactive). */
export function allFalsePositiveMarks(): readonly FalsePositiveMark[] {
  return store() ?? seed();
}

/** The mark that applies to an Observable in a Query: the Organization-wide mark wins over the Query's own. */
export function falsePositiveMark(
  queryId: string,
  observable: ObservableRef,
): FalsePositiveMark | undefined {
  const key = observableKey(observable.type, observable.value);
  const marks = allFalsePositiveMarks().filter((m) => m.key === key);
  return marks.find((m) => m.scope === 'org') ?? marks.find((m) => m.queryId === queryId);
}

export function isFalsePositive(queryId: string, observable: ObservableRef): boolean {
  return !!falsePositiveMark(queryId, observable);
}

/**
 * An Observable found by several Queries (Observables overview, Unified view) is a false positive when it is marked for
 * the Organization, or by every one of those Queries.
 */
export function isFalsePositiveForAll(key: string, queryIds: readonly string[]): boolean {
  const marks = allFalsePositiveMarks().filter((m) => m.key === key);
  return (
    marks.some((m) => m.scope === 'org') ||
    (queryIds.length > 0 && queryIds.every((q) => marks.some((m) => m.queryId === q)))
  );
}

/** Mark Observables as false positives (replaces earlier marks of these Observables in that scope). */
export function markFalsePositives(
  queryId: string,
  observables: readonly ObservableRef[],
  input: { reason: FalsePositiveReason; note?: string; orgWide: boolean },
): void {
  const keys = new Set(observables.map((i) => observableKey(i.type, i.value)));
  const scope: FalsePositiveScope = input.orgWide ? 'org' : 'query';
  const kept = allFalsePositiveMarks().filter(
    (m) =>
      !(
        keys.has(m.key) &&
        (input.orgWide ? m.scope === 'org' || m.queryId === queryId : m.queryId === queryId)
      ),
  );
  const at = new Date();
  const added = [...keys].map((key): FalsePositiveMark => ({
    key,
    scope,
    queryId: input.orgWide ? undefined : queryId,
    reason: input.reason,
    note: input.note?.trim() || undefined,
    by: MOCK_CURRENT_USER.username,
    at,
  }));
  store.set([...kept, ...added]);
}

/** Remove the marks that apply in this Query (its own mark and any Organization-wide mark). */
export function unmarkFalsePositives(queryId: string, observables: readonly ObservableRef[]): void {
  const keys = new Set(observables.map((i) => observableKey(i.type, i.value)));
  store.set(
    allFalsePositiveMarks().filter(
      (m) => !(keys.has(m.key) && (m.scope === 'org' || m.queryId === queryId)),
    ),
  );
}

/** For tests: back to the seeded marks. */
export function resetMockFalsePositives(): void {
  store.set(null);
}

/** Applies a Hide / Include / Only filter. */
export function applyFpFilter<T>(
  items: readonly T[],
  filter: FpFilter,
  isFp: (item: T) => boolean,
): T[] {
  return items.filter((i) =>
    filter === 'include' ? true : filter === 'only' ? isFp(i) : !isFp(i),
  );
}

export function fpFilterOf(param: string | undefined): FpFilter {
  return param === 'include' || param === 'only' ? param : 'hide';
}

/**
 * New Observables per Run without false positives: each false positive of a counted type is subtracted from the
 * Run that first saw it (the first Run starting at or after its first-seen time). Reactive.
 */
export function newObservablesWithoutFp(
  detail: MockQueryDetail,
  types: readonly ObservableType[],
): (run: MockRun) => number {
  const runsAsc = [...detail.runs].sort((a, b) => a.startedAt.getTime() - b.startedAt.getTime());
  const fpPerRun = new Map<string, number>();
  for (const observable of detail.observables) {
    if (!types.includes(observable.type) || !isFalsePositive(detail.query.id, observable)) continue;
    const run =
      runsAsc.find((r) => r.startedAt.getTime() >= observable.firstSeen.getTime()) ??
      runsAsc[runsAsc.length - 1];
    if (run) fpPerRun.set(run.id, (fpPerRun.get(run.id) ?? 0) + 1);
  }
  return (run) =>
    Math.max(
      0,
      types.reduce((n, t) => n + (run.newByType[t] ?? 0), 0) - (fpPerRun.get(run.id) ?? 0),
    );
}

/** Number of false positives among a Query's Observables (reactive). */
export function falsePositiveCount(queryId: string): number {
  return (getMockQueryDetail(queryId)?.observables ?? []).filter((i) => isFalsePositive(queryId, i))
    .length;
}
