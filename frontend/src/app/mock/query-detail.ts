/**
 * Deterministic mock data for the Query detail page (Runs, Observables, Alert rules, Alerts).
 * Generated per Query id with a seeded PRNG so the same Query always shows the same data.
 */
import { advisoryFactor } from './query-events';
import { type ConnectorId, type FoundQuery, findMockQuery } from './query-tree';

/** Fixed "now" so mock data and tests are stable. */
export const MOCK_NOW = new Date('2026-11-20T12:00:00Z');

export type ObservableType = 'ip' | 'domain' | 'url' | 'hash' | 'asn' | 'port';

export const OBSERVABLE_TYPE_LABELS: Record<ObservableType, string> = {
  ip: 'IP',
  domain: 'Domain',
  url: 'URL',
  hash: 'Hash',
  asn: 'ASN',
  port: 'Port/service',
};

export interface MockRun {
  id: string;
  startedAt: Date;
  durationMs: number;
  status: 'succeeded' | 'failed';
  error?: string;
  results: number;
  unique: number;
  /** New Observables of all types (see `newByType`; what counts depends on the Query's Tracked Observable types). */
  new: number;
  /** New Observables per type; sums to `new`. */
  newByType: Partial<Record<ObservableType, number>>;
  uniqueIps: number;
  quotaUsed: number;
}

export interface MockObservable {
  value: string;
  type: ObservableType;
  firstSeen: Date;
  lastSeen: Date;
  timesSeen: number;
  /** It matches an Asset of the Organization (live data only). */
  matchesAsset?: boolean;
}

export type AlertRuleType = 'new-hit' | 'volume-change' | 'anomaly' | 'asset-hit';

export type VolumeDirection = 'increase' | 'decrease' | 'either';
export type VolumeUnit = 'pct' | 'count';
export interface VolumeCondition {
  direction: VolumeDirection;
  unit: VolumeUnit;
  threshold: number;
}
export type AnomalySensitivity = 'low' | 'medium' | 'high';

export interface MockAlertRule {
  type: AlertRuleType;
  enabled: boolean;
  /** Volume change only: direction, unit and threshold vs the previous Run. */
  volume?: VolumeCondition;
  /** Anomaly only: how far outside the normal range a Run must be. */
  sensitivity?: AnomalySensitivity;
  /** Asset hit only: Asset ranges/domains to match. */
  assets?: string[];
  channels: string[];
}

export interface MockAlert {
  id: string;
  type: AlertRuleType;
  firedAt: Date;
  summary: string;
  status: 'open' | 'acknowledged';
}

export const ALERT_RULE_LABELS: Record<AlertRuleType, string> = {
  'new-hit': 'New hit detected',
  'volume-change': 'Volume change',
  anomaly: 'Anomaly',
  'asset-hit': 'Hit on my assets',
};

export interface MockQueryDetail extends FoundQuery {
  runs: MockRun[];
  observables: MockObservable[];
  alertRules: MockAlertRule[];
  alerts: MockAlert[];
}

const HOUR = 3_600_000;
const HISTORY_DAYS = 60;

export function seededRandom(seed: string): () => number {
  let h = 2166136261;
  for (const ch of seed) {
    h = Math.imul(h ^ ch.charCodeAt(0), 16777619);
  }
  return () => {
    h = Math.imul(h ^ (h >>> 15), 2246822507);
    h = Math.imul(h ^ (h >>> 13), 3266489909);
    h ^= h >>> 16;
    return (h >>> 0) / 4294967296;
  };
}

export function scheduleHours(schedule: string): number {
  if (schedule.includes('30 minutes')) return 0.5;
  if (schedule.startsWith('Hourly')) return 1;
  if (schedule.startsWith('Weekly')) return 168;
  const m = /Every (\d+) hours/.exec(schedule);
  return m ? Number(m[1]) : 24;
}

export const OBSERVABLE_TYPES_BY_CONNECTOR: Record<ConnectorId, ObservableType[]> = {
  shodan: ['ip', 'ip', 'ip', 'port', 'asn', 'domain'],
  censys: ['ip', 'ip', 'port', 'domain', 'asn'],
  urlscan: ['url', 'url', 'domain', 'domain', 'ip'],
  virustotal: ['hash', 'hash', 'hash', 'domain', 'ip'],
};

export const ASNS = [
  'AS1136 KPN',
  'AS3265 Xs4all',
  'AS33915 Vodafone NL',
  'AS50266 Odido',
  'AS20857 TransIP',
  'AS60781 LeaseWeb',
];
const TLDS = ['nl', 'com', 'net', 'eu', 'info'];
const WORDS = [
  'portal',
  'secure',
  'login',
  'mijn',
  'update',
  'cdn',
  'gateway',
  'remote',
  'vpn',
  'digid-verify',
];
const PORTS = [
  '80/http',
  '443/https',
  '102/s7',
  '502/modbus',
  '3389/rdp',
  '4800/moxa',
  '8080/http-alt',
];

export function makeObservableValue(type: ObservableType, rnd: () => number): string {
  const pick = <T>(xs: T[]): T => xs[Math.floor(rnd() * xs.length)];
  const ip = () =>
    `${pick([31, 37, 77, 80, 82, 85, 145, 178, 185, 213])}.${Math.floor(rnd() * 255)}.${Math.floor(rnd() * 255)}.${1 + Math.floor(rnd() * 253)}`;
  switch (type) {
    case 'ip':
      return ip();
    case 'port':
      return `${ip()}:${pick(PORTS)}`;
    case 'asn':
      return pick(ASNS);
    case 'domain':
      return `${pick(WORDS)}-${Math.floor(rnd() * 900 + 100)}.${pick(TLDS)}`;
    case 'url':
      return `https://${pick(WORDS)}-${Math.floor(rnd() * 900 + 100)}.${pick(TLDS)}/${pick(['login', 'auth', 'inloggen', 'verify'])}`;
    case 'hash':
      return Array.from({ length: 64 }, () => '0123456789abcdef'[Math.floor(rnd() * 16)]).join('');
  }
}

const cache = new Map<string, MockQueryDetail | undefined>();

/** Deterministic detail data for a Query (cached per id), or undefined if the id is unknown. */
export function getMockQueryDetail(id: string): MockQueryDetail | undefined {
  if (!cache.has(id)) {
    cache.set(id, buildMockQueryDetail(id));
  }
  return cache.get(id);
}

function buildMockQueryDetail(id: string): MockQueryDetail | undefined {
  const found = findMockQuery(id);
  if (!found) {
    return undefined;
  }
  const rnd = seededRandom(id);
  const step = scheduleHours(found.query.schedule) * HOUR;
  // Paused Queries stopped running ~3 days ago.
  const lastRunAt =
    MOCK_NOW.getTime() - (found.query.status === 'paused' ? 72 * HOUR : step * rnd());

  // 60 days of history, so the chart's date ranges (3 / 7 / 14 / 30 days, custom) have data.
  const runCount = Math.floor((HISTORY_DAYS * 24 * HOUR) / step);
  const base = 60 + Math.floor(rnd() * 140);
  // Separate stream for the per-type split, so the other mock data stays the same.
  const splitRnd = seededRandom(`${id}|new-by-type`);
  const typeMix = OBSERVABLE_TYPES_BY_CONNECTOR[found.query.connector];
  const runs: MockRun[] = Array.from({ length: runCount }, (_, i) => {
    const startedAt = lastRunAt - i * step;
    const failed = i !== 4 && rnd() < 0.06;
    // Slow growth towards "now", a daily rhythm, noise, and a few spikes (one 4 Runs ago).
    const trend = 1 - (i / runCount) * 0.35;
    const daily = 1 + 0.15 * Math.sin((startedAt / (24 * HOUR)) * 2 * Math.PI);
    const spike = i === 4 ? 1.6 : rnd() < 0.02 ? 1.4 + rnd() * 0.5 : 1;
    // Advisories (mock Events) take exposed systems offline: Results drop afterwards.
    const advisory = advisoryFactor(id, startedAt);
    const results = failed
      ? 0
      : Math.round(base * trend * daily * spike * advisory * (0.9 + rnd() * 0.2));
    // Many Results map to few unique Observables (e.g. 100 Results → ~10–18 unique).
    const unique = failed ? 0 : Math.max(1, Math.round(results * (0.08 + rnd() * 0.1)));
    const newCount = failed
      ? 0
      : spike > 1
        ? Math.round(unique * (0.2 + rnd() * 0.2))
        : rnd() < 0.35
          ? Math.round(rnd() * 3)
          : 0;
    const total = Math.min(newCount, unique, results);
    const newByType: Partial<Record<ObservableType, number>> = {};
    for (let n = 0; n < total; n++) {
      const t = typeMix[Math.floor(splitRnd() * typeMix.length)];
      newByType[t] = (newByType[t] ?? 0) + 1;
    }
    return {
      id: `${id}-run-${runCount - i}`,
      startedAt: new Date(startedAt),
      durationMs: failed ? 30_000 : Math.round(2_000 + rnd() * 25_000),
      status: failed ? 'failed' : 'succeeded',
      error: failed ? pickError(rnd) : undefined,
      results,
      unique,
      // A Run's new Observables are a subset of its Results.
      new: total,
      newByType,
      uniqueIps: failed ? 0 : Math.round(unique * (0.8 + rnd() * 0.2)),
      quotaUsed: failed ? 0 : Math.max(1, Math.ceil(results / 100)),
    };
  });

  const types = OBSERVABLE_TYPES_BY_CONNECTOR[found.query.connector];
  const oldest = runs[runs.length - 1].startedAt.getTime();
  const observables: MockObservable[] = Array.from({ length: 48 }, () => {
    const type = types[Math.floor(rnd() * types.length)];
    const first = oldest + rnd() * (lastRunAt - oldest);
    const last = first + rnd() * (lastRunAt - first);
    return {
      value: makeObservableValue(type, rnd),
      type,
      firstSeen: new Date(first),
      lastSeen: new Date(last),
      timesSeen: Math.max(1, Math.round((last - first) / step) + 1),
    };
  }).sort((a, b) => b.lastSeen.getTime() - a.lastSeen.getTime());

  const alertRules: MockAlertRule[] = [
    { type: 'new-hit', enabled: true, channels: ['Email', 'Slack #cti-alerts'] },
    {
      type: 'volume-change',
      enabled: true,
      volume: { direction: 'increase', unit: 'pct', threshold: 50 },
      channels: ['Mattermost ~soc'],
    },
    {
      type: 'asset-hit',
      enabled: rnd() > 0.3,
      assets: ['145.21.0.0/16', '193.177.0.0/17', '*.overheid.nl'],
      channels: ['Email', 'Slack #soc-urgent'],
    },
  ];

  const alerts: MockAlert[] = [
    {
      id: `${id}-a1`,
      type: 'new-hit',
      firedAt: runs[0].startedAt,
      summary: newObservablesSummary(runs[0].new || 3),
      status: 'open',
    },
    {
      id: `${id}-a2`,
      type: 'volume-change',
      firedAt: runs[4].startedAt,
      summary: spikeSummary(runs, 4),
      status: 'open',
    },
    {
      id: `${id}-a3`,
      type: 'asset-hit',
      firedAt: runs[9].startedAt,
      summary: `${observables[2].value} matches Asset 145.21.0.0/16`,
      status: 'acknowledged',
    },
  ];

  return { ...found, runs, observables, alertRules, alerts };
}

function pickError(rnd: () => number): string {
  const errors = [
    'HTTP 429: rate limit exceeded',
    'HTTP 401: invalid API key',
    'Timeout after 30 s',
  ];
  return errors[Math.floor(rnd() * errors.length)];
}

function newObservablesSummary(count: number): string {
  return `${count} new ${count === 1 ? 'Observable' : 'Observables'} in the last Run`;
}

/** "Results up 58% vs previous Run", comparing with the previous successful Run. */
function spikeSummary(runs: MockRun[], index: number): string {
  const previous = runs.slice(index + 1).find((r) => r.status === 'succeeded');
  const pct = previous
    ? Math.round((runs[index].results / Math.max(1, previous.results) - 1) * 100)
    : 0;
  return `Results up ${pct}% vs previous Run`;
}
