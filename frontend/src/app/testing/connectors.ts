import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { Connector, ConnectorList } from '../data-access/connectors-api';

const base = (
  ...envVars: string[]
): Pick<Connector, 'enabled' | 'organizationKey' | 'personalKey' | 'queries' | 'lastUsedAt'> => ({
  enabled: true,
  organizationKey: { source: 'none', envVars },
  personalKey: { set: false },
  queries: { total: 0, active: 0 },
  lastUsedAt: null,
});

/**
 * The Connectors as the backend serves them (GET /api/v1/connectors): Shodan's key from an environment
 * variable, Censys's stored, urlscan and VirusTotal without a key; all enabled.
 */
export const CONNECTOR_CATALOG: ConnectorList = {
  keyStorage: true,
  items: [
    {
      id: 'shodan',
      name: 'Shodan',
      description: 'Internet-wide search for exposed devices and services.',
      website: 'https://www.shodan.io/',
      statusUrl: 'https://status.shodan.io/',
      quotaUnit: { singular: 'query credit', plural: 'query credits', period: 'month' },
      ...base('SHODAN_API_KEY'),
      organizationKey: { source: 'env', envVars: ['SHODAN_API_KEY'], last4: '1234' },
    },
    {
      id: 'censys',
      name: 'Censys',
      description: 'Internet-wide host, service and certificate data.',
      website: 'https://censys.com/',
      statusUrl: 'https://status.censys.com/',
      quotaUnit: { singular: 'query credit', plural: 'query credits', period: 'month' },
      ...base('CENSYS_CLIENT_ID', 'CENSYS_CLIENT_SECRET'),
      organizationKey: {
        source: 'stored',
        envVars: ['CENSYS_CLIENT_ID', 'CENSYS_CLIENT_SECRET'],
        last4: 'ABCD',
      },
    },
    {
      id: 'urlscan',
      name: 'urlscan',
      description: 'Scans and searches websites, URLs and phishing pages.',
      website: 'https://urlscan.io/',
      statusUrl: 'https://status.urlscan.io/',
      quotaUnit: { singular: 'search', plural: 'searches', period: 'day' },
      ...base('URLSCAN_API_KEY'),
    },
    {
      id: 'virustotal',
      name: 'VirusTotal',
      description: 'Files, hashes, URLs and domains checked by many security engines.',
      website: 'https://www.virustotal.com/',
      statusUrl: null,
      quotaUnit: { singular: 'API request', plural: 'API requests', period: 'day' },
      ...base('VIRUSTOTAL_API_KEY'),
    },
  ],
};

/** The catalog with one Connector changed, e.g. withConnector('shodan', { enabled: false }). */
export function withConnector(id: Connector['id'], change: Partial<Connector>): ConnectorList {
  return {
    ...CONNECTOR_CATALOG,
    items: CONNECTOR_CATALOG.items.map((c) => (c.id === id ? { ...c, ...change } : c)),
  };
}

/** Waits for the page's GET /api/v1/connectors and answers it (pages load the catalog on their own). */
export async function answerConnectors(catalog: ConnectorList = CONNECTOR_CATALOG): Promise<void> {
  const http = TestBed.inject(HttpTestingController);
  for (let i = 0; i < 50; i++) {
    const open = http.match('/api/v1/connectors');
    if (open.length) {
      open.forEach((r) => r.flush(catalog));
      return;
    }
    await new Promise((resolve) => setTimeout(resolve));
  }
  throw new Error('no request to /api/v1/connectors');
}

/** For afterEach: answers a catalog request a test left open (e.g. after navigating to Home). */
export function answerOpenConnectorRequests(): void {
  TestBed.inject(HttpTestingController)
    .match('/api/v1/connectors')
    .forEach((r) => r.flush(CONNECTOR_CATALOG));
}

/**
 * Answers the key checks a page sent (POST /api/v1/connectors/{id}/key-check, e.g. the quota estimate on Create
 * Query) as valid keys without quota, after letting the page send them.
 */
export async function answerKeyChecks(): Promise<void> {
  const http = TestBed.inject(HttpTestingController);
  for (let i = 0; i < 5; i++) {
    await new Promise((resolve) => setTimeout(resolve));
    http
      .match((r) => r.url.endsWith('/key-check'))
      .forEach((r) => r.flush({ valid: true, keyUsed: 'env' }));
  }
}
