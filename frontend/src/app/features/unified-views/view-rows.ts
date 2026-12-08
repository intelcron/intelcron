import {
  allMockUnifiedViews,
  CONNECTOR_LABELS,
  type ConnectorId,
  MOCK_USERS,
  type MockUser,
} from '../../mock/query-tree';
import type { UnifiedView } from '../../data-access/unified-views-api';
import { getMockUnifiedViewDetail, overlapPct } from '../../mock/unified-view';
import { initials } from '../queries/query-rows';

/** One row of the Unified views overview table. */
export interface ViewRow {
  id: string;
  name: string;
  queryNames: string[];
  queryCount: number;
  /** Distinct Connectors of the member Queries, in member order. */
  connectors: ConnectorId[];
  connectorLabels: string[];
  /** Distinct Observables and overlap; undefined until the view's Observable data is built (real views, U2). */
  distinctObservables: number | undefined;
  /** % of distinct Observables found by more than one member Query. */
  overlapPct: number | undefined;
  pausedQueries: number;
  author: MockUser;
  lastUpdated: Date | undefined;
}

export interface ViewFilters {
  search: string;
  connectors: readonly string[];
  authors: readonly string[];
}

const unknownUser = (username: string): MockUser => ({
  username,
  displayName: username,
  initials: '?',
});

export function mockViewRows(): ViewRow[] {
  return allMockUnifiedViews().flatMap(({ view }) => {
    const detail = getMockUnifiedViewDetail(view.id);
    if (!detail) {
      return [];
    }
    const connectors = [...new Set(detail.queries.map((q) => q.connector))];
    return [
      {
        id: view.id,
        name: view.name,
        queryNames: detail.queries.map((q) => q.name),
        queryCount: detail.queries.length,
        connectors,
        connectorLabels: connectors.map((c) => CONNECTOR_LABELS[c]),
        distinctObservables: detail.observables.length,
        overlapPct: overlapPct(detail.observables),
        pausedQueries: detail.queries.filter((q) => q.status === 'paused').length,
        author: MOCK_USERS.find((u) => u.username === view.author) ?? unknownUser(view.author),
        lastUpdated: detail.lastUpdated,
      },
    ];
  });
}

/** AND across filters, OR within one; search matches the view name and member Query names. */
export function filterViewRows(rows: readonly ViewRow[], f: ViewFilters): ViewRow[] {
  const search = f.search.trim().toLowerCase();
  return rows.filter(
    (r) =>
      (!f.connectors.length || r.connectors.some((c) => f.connectors.includes(c))) &&
      (!f.authors.length || f.authors.includes(r.author.username)) &&
      (!search || [r.name, ...r.queryNames].some((n) => n.toLowerCase().includes(search))),
  );
}

/** A Unified view from the API as a table row (Distinct Observables and Overlap from its `observableCounts`, if any). */
export function toViewRow(v: UnifiedView): ViewRow {
  const connectors = [...new Set(v.members.map((m) => m.connector))];
  return {
    id: v.id,
    name: v.name,
    queryNames: v.members.map((m) => m.name),
    queryCount: v.members.length,
    connectors,
    connectorLabels: connectors.map((c) => CONNECTOR_LABELS[c]),
    distinctObservables: v.observableCounts?.distinct,
    overlapPct: v.observableCounts?.overlapPct,
    pausedQueries: v.members.filter((m) => m.status === 'paused').length,
    author: {
      username: v.author.id,
      displayName: v.author.displayName,
      initials: initials(v.author.displayName),
    },
    lastUpdated: new Date(v.updatedAt),
  };
}
