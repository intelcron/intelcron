import { Injectable, signal } from '@angular/core';

/**
 * Mock Events: real-world occurrences (CVE, advisory, incident) marked on a Query's trend chart.
 * Prototype: Events belong to one Query and live in memory only (reset on reload).
 * Open question (docs/PRODUCT.md): share Events across the Organization and several Queries / Unified views.
 */

export type EventCategory = 'vulnerability' | 'advisory' | 'incident' | 'other';

export const EVENT_CATEGORY_LABELS: Record<EventCategory, string> = {
  vulnerability: 'Vulnerability',
  advisory: 'Advisory',
  incident: 'Incident',
  other: 'Other',
};

export interface MockEvent {
  id: string;
  name: string;
  date: Date;
  category: EventCategory;
  url?: string;
  note?: string;
}

const DAY = 86_400_000;
const NOW = Date.parse('2026-11-20T12:00:00Z');

const danfossEvents = (prefix: string): MockEvent[] => [
  {
    id: `${prefix}-e1`,
    name: 'CVE-2026-XXXXX: AK-SM auth bypass',
    date: new Date(NOW - 19 * DAY),
    category: 'vulnerability',
    url: 'https://www.cve.org/',
    note: 'Placeholder CVE for the prototype.',
  },
  {
    id: `${prefix}-e2`,
    name: 'NCSC advisory: patch or shield AK-SM',
    date: new Date(NOW - 5 * DAY),
    category: 'advisory',
    url: 'https://advisories.ncsc.nl/',
    note: 'Advice to take AK-SM web interfaces off the internet.',
  },
];

/** Seed Events per Query id. */
export const MOCK_EVENTS: Readonly<Record<string, readonly MockEvent[]>> = {
  'q-danfoss-shodan': danfossEvents('q-danfoss-shodan'),
  'q-danfoss-censys': danfossEvents('q-danfoss-censys'),
};

/**
 * Mock exposure effect: after an advisory, Results drop by up to `ADVISORY_DROP` over a few days
 * (owners take systems offline). Used by the Run generator so the chart shows the effect.
 */
const ADVISORY_DROP = 0.5;
const ADVISORY_RAMP_DAYS = 3;

export function advisoryFactor(queryId: string, time: number): number {
  return (MOCK_EVENTS[queryId] ?? [])
    .filter((e) => e.category === 'advisory' && time > e.date.getTime())
    .reduce((factor, e) => {
      const progress = Math.min(1, (time - e.date.getTime()) / (ADVISORY_RAMP_DAYS * DAY));
      return factor * (1 - ADVISORY_DROP * progress);
    }, 1);
}

/** In-memory Event store, so Events added in the UI survive tab switches until reload. */
@Injectable({ providedIn: 'root' })
export class MockEventStore {
  private readonly events = signal<Record<string, readonly MockEvent[]>>({ ...MOCK_EVENTS });
  private nextId = 1;

  /** Events of a Query, oldest first. */
  forQuery(queryId: string): MockEvent[] {
    return [...(this.events()[queryId] ?? [])].sort((a, b) => a.date.getTime() - b.date.getTime());
  }

  add(queryId: string, event: Omit<MockEvent, 'id'>): void {
    const created: MockEvent = { ...event, id: `${queryId}-new-${this.nextId++}` };
    this.events.update((all) => ({ ...all, [queryId]: [...(all[queryId] ?? []), created] }));
  }

  remove(queryId: string, eventId: string): void {
    this.events.update((all) => ({
      ...all,
      [queryId]: (all[queryId] ?? []).filter((e) => e.id !== eventId),
    }));
  }
}
