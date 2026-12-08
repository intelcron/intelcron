/**
 * Tracked Observable types (docs/PRODUCT.md): per Query, the Observable types that count as *new* in the chart, key
 * numbers and New hit alerts. All types are always extracted; this is a view on the stored data.
 * Prototype: changes are kept in memory (signals, so pages update and history is "recalculated").
 */
import { signal } from '@angular/core';
import type { ObservableType, MockRun } from './query-detail';
import type { ConnectorId, MockQuery } from './query-tree';

export const ALL_OBSERVABLE_TYPES: readonly ObservableType[] = [
  'ip',
  'port',
  'domain',
  'url',
  'hash',
  'asn',
];

export const DEFAULT_TRACKED_TYPES: Record<ConnectorId, readonly ObservableType[]> = {
  shodan: ['ip', 'port'],
  censys: ['ip', 'port'],
  urlscan: ['domain', 'url'],
  virustotal: ['hash'],
};

/** One-line explanation per Observable type, shown next to the checkbox. */
export const OBSERVABLE_TYPE_HINTS: Record<ObservableType, string> = {
  ip: 'Host address; the usual subject of Shodan and Censys results',
  port: 'An exposed service on a host, e.g. 502/modbus',
  domain: 'Hostname or registered domain; often context on host searches',
  url: 'Full URL of a page; the subject of urlscan results',
  hash: 'File hash; the subject of VirusTotal results',
  asn: 'Network a host belongs to; usually context, changes rarely',
};

/** Seed deviations from the Connector default (demo: Danfoss on Shodan also tracks domains). */
const SEED: Readonly<Record<string, readonly ObservableType[]>> = {
  'q-danfoss-shodan': ['ip', 'port', 'domain'],
};

const overrides = signal<Readonly<Record<string, readonly ObservableType[]>>>({ ...SEED });

const ordered = (types: readonly ObservableType[]) =>
  ALL_OBSERVABLE_TYPES.filter((t) => types.includes(t));

/** Tracked Observable types of a Query (reactive: reads a signal). */
export function trackedTypes(query: Pick<MockQuery, 'id' | 'connector'>): ObservableType[] {
  return ordered(overrides()[query.id] ?? DEFAULT_TRACKED_TYPES[query.connector]);
}

export function setTrackedTypes(queryId: string, types: readonly ObservableType[]): void {
  if (types.length) {
    overrides.update((all) => ({ ...all, [queryId]: ordered(types) }));
  }
}

/** For tests: back to the seeded state. */
export function resetMockTrackedTypes(): void {
  overrides.set({ ...SEED });
}

/** New Observables of a Run that count, given the tracked types. */
export function trackedNew(
  run: Pick<MockRun, 'newByType'>,
  types: readonly ObservableType[],
): number {
  return types.reduce((n, t) => n + (run.newByType[t] ?? 0), 0);
}

export const typeList = (
  types: readonly ObservableType[],
  labels: Record<ObservableType, string>,
): string => types.map((t) => labels[t]).join(', ');
