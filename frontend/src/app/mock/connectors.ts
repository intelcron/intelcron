/**
 * Mock Connectors: per platform a description, links, API key state and an Organization-wide enabled flag
 * (in memory; a signal so every page updates).
 */
import { MOCK_NOW } from './query-detail';
import { CONNECTOR_LABELS, type ConnectorId } from './query-tree';
import { QUOTA_UNITS, type QuotaUnit } from './test-search';

export interface MockConnectorInfo {
  id: ConnectorId;
  name: string;
  /** Short monogram for the logo tile (official logos: open question, trademarks). */
  monogram: string;
  description: string;
  website: string;
  /** Official status page; null when the platform has none publicly. */
  statusUrl: string | null;
  apiKey: 'organization' | 'none';
}

const INFO: Record<ConnectorId, Omit<MockConnectorInfo, 'id' | 'name'>> = {
  shodan: {
    monogram: 'S',
    description: 'Internet-wide search for exposed devices and services.',
    website: 'https://www.shodan.io/',
    statusUrl: 'https://status.shodan.io/',
    apiKey: 'organization',
  },
  censys: {
    monogram: 'C',
    description: 'Internet-wide host, service and certificate data.',
    website: 'https://censys.com/',
    statusUrl: 'https://status.censys.com/',
    apiKey: 'organization',
  },
  urlscan: {
    monogram: 'u',
    description: 'Scans and searches websites, URLs and phishing pages.',
    website: 'https://urlscan.io/',
    statusUrl: 'https://status.urlscan.io/',
    apiKey: 'organization',
  },
  virustotal: {
    monogram: 'VT',
    description: 'Files, hashes, URLs and domains checked by many security engines.',
    website: 'https://www.virustotal.com/',
    statusUrl: null,
    apiKey: 'organization',
  },
};

export const CONNECTOR_IDS = Object.keys(CONNECTOR_LABELS) as ConnectorId[];

export function connectorInfo(id: ConnectorId): MockConnectorInfo {
  return { id, name: CONNECTOR_LABELS[id], ...INFO[id] };
}

/** When the quota resets, e.g. "Resets Dec 1" (monthly) or "Resets daily at 00:00 UTC". */
export function quotaReset(unit: QuotaUnit, now: Date = MOCK_NOW): string {
  if (unit.period === 'day') {
    return 'Resets daily at 00:00 UTC';
  }
  const next = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 1));
  return `Resets ${next.toLocaleDateString('en', { month: 'short', day: 'numeric', timeZone: 'UTC' })}`;
}

export function quotaUnit(id: ConnectorId): QuotaUnit {
  return QUOTA_UNITS[id];
}
