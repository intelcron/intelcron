import type { UnifiedView } from '../data-access/unified-views-api';
import type { Query, QueryList, QueryTree } from '../data-access/queries-api';

const ANA = { id: '019c1d6e-0000-7000-8000-0000000000a1', displayName: 'Ana Analyst' };
const ADA = { id: '019c1d6e-0000-7000-8000-0000000000a2', displayName: 'Ada Admin' };

export const FOLDER_OT = {
  id: '019c1d6e-0000-7000-8000-0000000000f1',
  name: 'OT Devices',
  parentId: null,
};
export const FOLDER_PLC = {
  id: '019c1d6e-0000-7000-8000-0000000000f2',
  name: 'PLCs',
  parentId: FOLDER_OT.id,
};

/** Two Queries as the API returns them. */
export const S7_QUERY: Query = {
  id: '019c1d6e-0000-7000-8000-0000000000b1',
  name: 'S7comm on port 102 (NL)',
  description: 'Siemens S7 PLCs reachable from the internet.\nSee the NCSC advisory.',
  connector: 'shodan',
  query: 'port:102 "Siemens" country:NL',
  schedule: { kind: 'preset', value: 'every-6-hours' },
  trackedTypes: ['ip', 'port'],
  labels: ['OT', 'NL'],
  folderId: FOLDER_PLC.id,
  status: 'active',
  maxResults: 100,
  confidence: 'medium',
  tlp: 'amber',
  nextRunAt: '2026-11-27T12:00:00Z',
  lastRunAt: null,
  author: ANA,
  createdAt: '2026-11-27T09:00:00Z',
  updatedAt: '2026-11-27T09:00:00Z',
};
export const DANFOSS_QUERY: Query = {
  ...S7_QUERY,
  id: '019c1d6e-0000-7000-8000-0000000000b2',
  name: 'Danfoss AK-SM',
  query: 'http.title:"Danfoss"',
  schedule: { kind: 'cron', value: '0 6 * * 1-5' },
  labels: ['NL'],
  folderId: null,
  status: 'paused',
  nextRunAt: null,
  lastRunAt: '2026-11-26T06:01:00Z',
  author: ADA,
};

export function queryList(items: Query[] = [S7_QUERY, DANFOSS_QUERY]): QueryList {
  return {
    items,
    page: 1,
    pageSize: 200,
    total: items.length,
    facets: {
      connectors: [{ value: 'shodan', label: 'shodan', count: 2 }],
      authors: [
        { value: ADA.id, label: ADA.displayName, count: 1 },
        { value: ANA.id, label: ANA.displayName, count: 1 },
      ],
      labels: [
        { value: 'NL', label: 'NL', count: 2 },
        { value: 'OT', label: 'OT', count: 1 },
      ],
      statuses: [
        { value: 'active', label: 'active', count: 1 },
        { value: 'paused', label: 'paused', count: 1 },
      ],
    },
  };
}

export const QUERY_TREE: QueryTree = {
  folders: [FOLDER_OT, FOLDER_PLC],
  queries: [
    {
      id: S7_QUERY.id,
      name: S7_QUERY.name,
      connector: 'shodan',
      status: 'active',
      folderId: FOLDER_PLC.id,
    },
    {
      id: DANFOSS_QUERY.id,
      name: DANFOSS_QUERY.name,
      connector: 'shodan',
      status: 'paused',
      folderId: null,
    },
  ],
  views: [{ id: '019c1d6e-0000-7000-8000-0000000000e1', name: 'OT in NL', folderId: FOLDER_OT.id }],
};

/** A Unified view of S7_QUERY and DANFOSS_QUERY in FOLDER_OT. */
export const OT_VIEW: UnifiedView = {
  id: '019c1d6e-0000-7000-8000-0000000000e1',
  name: 'OT in NL',
  description: '',
  folderId: FOLDER_OT.id,
  author: { id: '019c1d6e-0000-7000-8000-0000000000a1', displayName: 'Ana Analyst' },
  members: [
    {
      id: DANFOSS_QUERY.id,
      name: DANFOSS_QUERY.name,
      connector: 'shodan',
      status: 'paused',
      trackedTypes: ['ip', 'port'],
      addedAt: '2026-11-30T10:00:00Z',
    },
    {
      id: S7_QUERY.id,
      name: S7_QUERY.name,
      connector: 'shodan',
      status: 'active',
      trackedTypes: ['ip', 'port'],
      addedAt: '2026-11-30T10:00:00Z',
    },
  ],
  connectors: ['shodan'],
  createdAt: '2026-11-30T10:00:00Z',
  updatedAt: '2026-11-30T10:00:00Z',
};
