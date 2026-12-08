/**
 * Mock "My queries" tree for prototyping: Folders holding Queries and Unified views (glossary, docs/PRODUCT.md).
 * Query strings are illustrative, not validated against each platform.
 */

export type ConnectorId = 'shodan' | 'censys' | 'urlscan' | 'virustotal';

export const CONNECTOR_LABELS: Record<ConnectorId, string> = {
  shodan: 'Shodan',
  censys: 'Censys',
  urlscan: 'urlscan',
  virustotal: 'VirusTotal',
};

export type QueryStatus = 'active' | 'paused';

export interface MockQuery {
  kind: 'query';
  id: string;
  /** User-given name (placeholder values for now). */
  name: string;
  status: QueryStatus;
  connector: ConnectorId;
  query: string;
  schedule: string;
  /** Username of the User who created the Query. */
  author: string;
  /** User-defined tags for organizing and filtering. */
  labels: string[];
}

export interface MockUser {
  username: string;
  displayName: string;
  initials: string;
}

/** Mock Organization members (authors of Queries). */
export const MOCK_USERS: readonly MockUser[] = [
  { username: 'jdoe', displayName: 'Jane Doe', initials: 'JD' },
  { username: 'mvisser', displayName: 'Mark Visser', initials: 'MV' },
  { username: 'sdejong', displayName: 'Sanne de Jong', initials: 'SJ' },
  { username: 'pbakker', displayName: 'Pieter Bakker', initials: 'PB' },
];

/** Optional, read-only combination of Queries with one de-duplicated Observable list (no Runs of its own). */
export interface MockUnifiedView {
  kind: 'view';
  id: string;
  name: string;
  /** Member Query ids (any Connectors; a Query can be in several views). */
  queryIds: string[];
  /** Username of the User who created the Unified view. */
  author: string;
}

export interface MockFolder {
  kind: 'folder';
  id: string;
  name: string;
  children: (MockFolder | MockQuery | MockUnifiedView)[];
}

export type TreeNode = MockFolder | MockQuery | MockUnifiedView;

export const MOCK_QUERY_TREE: MockFolder[] = [
  {
    kind: 'folder',
    id: 'f-ot',
    name: 'OT Devices',
    children: [
      {
        kind: 'folder',
        id: 'f-ot-siemens',
        name: 'Siemens S7 PLCs',
        children: [
          {
            kind: 'query',
            id: 'q-s7-shodan',
            name: 'S7comm on port 102 (NL)',
            status: 'active',
            connector: 'shodan',
            query: 'port:102 "Siemens, SIMATIC" country:NL',
            schedule: 'Every 6 hours',
            author: 'jdoe',
            labels: ['OT', 'NL', 'ICS'],
          },
          {
            kind: 'query',
            id: 'q-s7-censys',
            name: 'S7 service fingerprint (NL)',
            status: 'active',
            connector: 'censys',
            query: 'services.service_name: "S7" and location.country_code: "NL"',
            schedule: 'Daily',
            author: 'mvisser',
            labels: ['OT', 'NL', 'ICS'],
          },
          {
            kind: 'view',
            id: 'v-s7-nl',
            name: 'Siemens S7 PLCs exposed in NL',
            queryIds: ['q-s7-shodan', 'q-s7-censys'],
            author: 'mvisser',
          },
        ],
      },
      {
        kind: 'folder',
        id: 'f-ot-modicon',
        name: 'Schneider Modicon',
        children: [
          {
            kind: 'query',
            id: 'q-modicon-shodan',
            name: 'Modbus 502 Schneider banner',
            status: 'active',
            connector: 'shodan',
            query: 'port:502 "Schneider Electric" country:NL,BE,LU',
            schedule: 'Daily',
            author: 'mvisser',
            labels: ['OT', 'Benelux', 'ICS'],
          },
        ],
      },
      {
        kind: 'folder',
        id: 'f-ot-danfoss',
        name: 'Danfoss refrigeration',
        children: [
          {
            kind: 'query',
            id: 'q-danfoss-shodan',
            name: 'Danfoss AK-SM web UI',
            status: 'active',
            connector: 'shodan',
            query: 'http.title:"Danfoss" "AK-SM" country:NL',
            schedule: 'Every 12 hours',
            author: 'jdoe',
            labels: ['OT', 'NL', 'Refrigeration'],
          },
          {
            kind: 'query',
            id: 'q-danfoss-censys',
            name: 'Danfoss HTML title (NL)',
            status: 'active',
            connector: 'censys',
            query: 'services.http.response.html_title: "Danfoss" and location.country_code: "NL"',
            schedule: 'Daily',
            author: 'jdoe',
            labels: ['OT', 'NL', 'Refrigeration'],
          },
          {
            kind: 'view',
            id: 'v-danfoss-nl',
            name: 'Danfoss fridges exposed in NL',
            queryIds: ['q-danfoss-shodan', 'q-danfoss-censys'],
            author: 'jdoe',
          },
        ],
      },
      {
        kind: 'folder',
        id: 'f-ot-moxa',
        name: 'Moxa NPort',
        children: [
          {
            kind: 'query',
            id: 'q-moxa-shodan',
            name: 'NPort admin on port 4800',
            status: 'paused',
            connector: 'shodan',
            query: '"Moxa Nport Device" port:4800',
            schedule: 'Daily',
            author: 'pbakker',
            labels: ['OT', 'Serial'],
          },
        ],
      },
      {
        kind: 'view',
        id: 'v-ot-remote-access',
        name: 'OT remote access in Benelux',
        queryIds: ['q-moxa-shodan', 'q-modicon-shodan', 'q-s7-shodan'],
        author: 'pbakker',
      },
    ],
  },
  {
    kind: 'folder',
    id: 'f-gov',
    name: 'Critical government',
    children: [
      {
        kind: 'query',
        id: 'q-netscaler-shodan',
        name: 'NetScaler Gateway login pages',
        status: 'active',
        connector: 'shodan',
        query: 'http.title:"NetScaler Gateway" hostname:".overheid.nl"',
        schedule: 'Every 30 minutes',
        author: 'sdejong',
        labels: ['Gov', 'NL', 'Citrix'],
      },
      {
        kind: 'query',
        id: 'q-netscaler-censys',
        name: 'NetScaler title on overheid.nl',
        status: 'active',
        connector: 'censys',
        query: 'services.http.response.html_title: "NetScaler" and dns.names: "*.overheid.nl"',
        schedule: 'Hourly',
        author: 'sdejong',
        labels: ['Gov', 'NL', 'Citrix'],
      },
      {
        kind: 'view',
        id: 'v-netscaler-gov',
        name: 'NetScaler gateways on gov domains',
        queryIds: ['q-netscaler-shodan', 'q-netscaler-censys'],
        author: 'sdejong',
      },
      {
        kind: 'query',
        id: 'q-rdp-shodan',
        name: 'RDP 3389 on gov.nl hosts',
        status: 'active',
        connector: 'shodan',
        query: 'port:3389 "Remote Desktop" hostname:".gov.nl"',
        schedule: 'Hourly',
        author: 'pbakker',
        labels: ['Gov', 'NL', 'RDP'],
      },
      {
        kind: 'query',
        id: 'q-digid-urlscan',
        name: 'DigiD look-alike pages',
        status: 'active',
        connector: 'urlscan',
        query: 'page.title:"DigiD" AND NOT page.domain:digid.nl',
        schedule: 'Every 30 minutes',
        author: 'sdejong',
        labels: ['Gov', 'Phishing'],
      },
    ],
  },
  {
    kind: 'folder',
    id: 'f-malware',
    name: 'Malware infrastructure',
    children: [
      {
        kind: 'query',
        id: 'q-cs-shodan',
        name: 'Cobalt Strike default JARM',
        status: 'active',
        connector: 'shodan',
        query: 'ssl.jarm:"07d14d16d21d21d07c42d41d00041d24a458a375eef0c576d23a7bab9a9fb1"',
        schedule: 'Every 6 hours',
        author: 'jdoe',
        labels: ['Malware', 'C2'],
      },
      {
        kind: 'query',
        id: 'q-cs-censys',
        name: 'Cobalt Strike product tag',
        status: 'active',
        connector: 'censys',
        query: 'services.software.product: "Cobalt Strike"',
        schedule: 'Every 6 hours',
        author: 'mvisser',
        labels: ['Malware', 'C2'],
      },
      {
        kind: 'view',
        id: 'v-cobalt-strike',
        name: 'Cobalt Strike team servers',
        queryIds: ['q-cs-shodan', 'q-cs-censys'],
        author: 'mvisser',
      },
      {
        kind: 'query',
        id: 'q-asyncrat-vt',
        name: 'AsyncRAT PE samples (Nov)',
        status: 'paused',
        connector: 'virustotal',
        query: 'engines:asyncrat type:peexe fs:2026-11-01+',
        schedule: 'Daily',
        author: 'pbakker',
        labels: ['Malware', 'RAT'],
      },
    ],
  },
];

export interface FoundQuery {
  query: MockQuery;
  /** Folders from the root down to the Query. */
  folders: MockFolder[];
  /** Unified views this Query is a member of. */
  views: MockUnifiedView[];
}

function walk(
  nodes: TreeNode[],
  visit: (node: TreeNode, folders: MockFolder[]) => void,
  folders: MockFolder[] = [],
): void {
  for (const node of nodes) {
    visit(node, folders);
    if (node.kind === 'folder') {
      walk(node.children, visit, [...folders, node]);
    }
  }
}

/** Finds a Query, its Folder path and the Unified views it belongs to in the mock tree. */
export function findMockQuery(id: string): FoundQuery | undefined {
  let found: Omit<FoundQuery, 'views'> | undefined;
  const views: MockUnifiedView[] = [];
  walk(MOCK_QUERY_TREE, (node, folders) => {
    if (node.kind === 'query' && node.id === id) {
      found = { query: node, folders };
    } else if (node.kind === 'view' && node.queryIds.includes(id)) {
      views.push(node);
    }
  });
  return found && { ...found, views };
}

/** Finds a Unified view by id in the mock tree. */
export function findMockUnifiedView(id: string): MockUnifiedView | undefined {
  let view: MockUnifiedView | undefined;
  walk(MOCK_QUERY_TREE, (node) => {
    if (node.kind === 'view' && node.id === id) {
      view = node;
    }
  });
  return view;
}

/** All Queries in the mock tree, depth-first, with their Folder path. */
export function allMockQueries(): { query: MockQuery; folders: MockFolder[] }[] {
  const result: { query: MockQuery; folders: MockFolder[] }[] = [];
  walk(MOCK_QUERY_TREE, (node, folders) => {
    if (node.kind === 'query') {
      result.push({ query: node, folders });
    }
  });
  return result;
}

/** All Folders, depth-first, with their full path ("OT Devices / Danfoss refrigeration"). */
export function allMockFolders(): { id: string; path: string }[] {
  const result: { id: string; path: string }[] = [];
  walk(MOCK_QUERY_TREE, (node, folders) => {
    if (node.kind === 'folder') {
      result.push({ id: node.id, path: [...folders, node].map((f) => f.name).join(' / ') });
    }
  });
  return result;
}

/** All Labels in use, sorted. */
export function allMockLabels(): string[] {
  return [...new Set(allMockQueries().flatMap(({ query }) => query.labels))].sort((a, b) =>
    a.localeCompare(b),
  );
}

/** All Unified views, depth-first, with their Folder path. */
export function allMockUnifiedViews(): { view: MockUnifiedView; folders: MockFolder[] }[] {
  const result: { view: MockUnifiedView; folders: MockFolder[] }[] = [];
  walk(MOCK_QUERY_TREE, (node, folders) => {
    if (node.kind === 'view') {
      result.push({ view: node, folders });
    }
  });
  return result;
}
