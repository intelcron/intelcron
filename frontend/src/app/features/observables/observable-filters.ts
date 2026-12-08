import { MOCK_NOW } from '../../mock/query-detail';
import type { OrgObservable } from '../../mock/org-observables';

const DAY = 86_400_000;

export type FoundInBucket = '1' | '2-3' | '4+';
export type LastSeenBucket = '24h' | '7d' | '30d' | 'older';

export const FOUND_IN_LABELS: Record<FoundInBucket, string> = {
  '1': '1 Query',
  '2-3': '2–3 Queries',
  '4+': '4 or more Queries',
};
export const LAST_SEEN_LABELS: Record<LastSeenBucket, string> = {
  '24h': 'Last 24 hours',
  '7d': '1–7 days ago',
  '30d': '7–30 days ago',
  older: 'Over 30 days ago',
};

export interface ObservableFilters {
  search: string;
  types: readonly string[];
  connectors: readonly string[];
  found: readonly string[];
  seen: readonly string[];
  labels: readonly string[];
}

export function foundInBucket(observable: OrgObservable): FoundInBucket {
  const n = observable.sightings.length;
  return n <= 1 ? '1' : n <= 3 ? '2-3' : '4+';
}

/** Disjoint buckets by age of the last observation, relative to `now`. */
export function lastSeenBucket(
  observable: Pick<OrgObservable, 'lastSeen'>,
  now: Date = MOCK_NOW,
): LastSeenBucket {
  const age = now.getTime() - observable.lastSeen.getTime();
  return age <= DAY ? '24h' : age <= 7 * DAY ? '7d' : age <= 30 * DAY ? '30d' : 'older';
}

/** AND across filters, OR within one; search matches the Observable value. */
export function filterOrgObservables(
  observables: readonly OrgObservable[],
  f: ObservableFilters,
  now: Date = MOCK_NOW,
): OrgObservable[] {
  const search = f.search.trim().toLowerCase();
  const any = (selected: readonly string[], value: string) =>
    !selected.length || selected.includes(value);
  return observables.filter(
    (i) =>
      any(f.types, i.type) &&
      (!f.connectors.length || i.connectors.some((c) => f.connectors.includes(c))) &&
      any(f.found, foundInBucket(i)) &&
      any(f.seen, lastSeenBucket(i, now)) &&
      (!f.labels.length || i.labels.some((l) => f.labels.includes(l))) &&
      (!search || i.value.toLowerCase().includes(search)),
  );
}
