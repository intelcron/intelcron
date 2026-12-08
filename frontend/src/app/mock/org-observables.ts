/**
 * Mock Organization-wide Observable index: every Observable once, unique by (type, value) across all Queries, with
 * per-Query sightings. Includes the overlap modelled in the Unified views, so counts there match.
 */
import { getMockQueryDetail, type ObservableType } from './query-detail';
import {
  allMockQueries,
  allMockUnifiedViews,
  type ConnectorId,
  type MockQuery,
  type MockUnifiedView,
} from './query-tree';
import { getMockUnifiedViewDetail } from './unified-view';

export interface ObservableSighting {
  query: MockQuery;
  firstSeen: Date;
  lastSeen: Date;
  timesSeen: number;
}

export interface OrgObservable {
  /** Stable key: `${type}|${value lower-cased}`. */
  key: string;
  value: string;
  type: ObservableType;
  sightings: ObservableSighting[];
  /** Distinct Connectors that found it. */
  connectors: ConnectorId[];
  /** Labels of the Queries that found it. */
  labels: string[];
  firstSeen: Date;
  lastSeen: Date;
  /** Unified views whose de-duplicated list contains this Observable. */
  views: MockUnifiedView[];
}

export const observableKey = (type: ObservableType, value: string): string =>
  `${type}|${value.toLowerCase()}`;

let cache: OrgObservable[] | null = null;

/** All unique Observables in the Organization, most recently observed first (cached). */
export function mockOrgObservables(): OrgObservable[] {
  cache ??= build();
  return cache;
}

function build(): OrgObservable[] {
  const byKey = new Map<string, OrgObservable>();
  const queries = allMockQueries().map(({ query }) => query);
  const queryById = new Map(queries.map((q) => [q.id, q]));

  const addSighting = (type: ObservableType, value: string, sighting: ObservableSighting) => {
    const key = observableKey(type, value);
    const entry =
      byKey.get(key) ??
      ({
        key,
        value,
        type,
        sightings: [],
        connectors: [],
        labels: [],
        firstSeen: sighting.firstSeen,
        lastSeen: sighting.lastSeen,
        views: [],
      } satisfies OrgObservable);
    const existing = entry.sightings.find((s) => s.query.id === sighting.query.id);
    if (existing) {
      existing.firstSeen =
        sighting.firstSeen < existing.firstSeen ? sighting.firstSeen : existing.firstSeen;
      existing.lastSeen =
        sighting.lastSeen > existing.lastSeen ? sighting.lastSeen : existing.lastSeen;
    } else {
      entry.sightings.push(sighting);
    }
    byKey.set(key, entry);
  };

  for (const query of queries) {
    for (const observable of getMockQueryDetail(query.id)?.observables ?? []) {
      addSighting(observable.type, observable.value, {
        query,
        firstSeen: observable.firstSeen,
        lastSeen: observable.lastSeen,
        timesSeen: observable.timesSeen,
      });
    }
  }

  // Overlap from the Unified views: an Observable there may be found by several member Queries.
  for (const { view } of allMockUnifiedViews()) {
    for (const observable of getMockUnifiedViewDetail(view.id)?.observables ?? []) {
      for (const queryId of observable.queryIds) {
        const query = queryById.get(queryId);
        if (query) {
          addSighting(observable.type, observable.value, {
            query,
            firstSeen: observable.firstSeen,
            lastSeen: observable.lastSeen,
            timesSeen: 1,
          });
        }
      }
      byKey.get(observableKey(observable.type, observable.value))?.views.push(view);
    }
  }

  return [...byKey.values()]
    .map((e) => ({
      ...e,
      sightings: e.sightings.sort((a, b) => b.lastSeen.getTime() - a.lastSeen.getTime()),
      connectors: [...new Set(e.sightings.map((s) => s.query.connector))],
      labels: [...new Set(e.sightings.flatMap((s) => s.query.labels))],
      firstSeen: new Date(Math.min(...e.sightings.map((s) => s.firstSeen.getTime()))),
      lastSeen: new Date(Math.max(...e.sightings.map((s) => s.lastSeen.getTime()))),
      views: [...new Set(e.views)],
    }))
    .sort((a, b) => b.lastSeen.getTime() - a.lastSeen.getTime());
}
