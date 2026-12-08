import type { Query } from '../../data-access/queries-api';
import { CONNECTOR_LABELS } from '../../mock/query-tree';
import { scheduleHoursOf, scheduleText } from './schedules';

/** One row of the Queries overview table. */
export interface QueryRow {
  id: string;
  name: string;
  query: string;
  labels: readonly string[];
  status: Query['status'];
  connector: Query['connector'];
  connectorLabel: string;
  schedule: string;
  /** Schedule interval in hours, for sorting. */
  scheduleHours: number;
  author: { id: string; displayName: string; initials: string };
  /** When the last Run ended, succeeded or failed (skipped Runs do not count). */
  lastRunAt: Date | undefined;
}

/** "Ada Admin" → "AA". */
export function initials(name: string): string {
  return (
    name
      .split(/\s+/)
      .filter(Boolean)
      .slice(0, 2)
      .map((p) => p[0]?.toUpperCase())
      .join('') || '?'
  );
}

/** A Query from the API as a table row. */
export function toQueryRow(q: Query): QueryRow {
  return {
    id: q.id,
    name: q.name,
    query: q.query,
    labels: q.labels,
    status: q.status,
    connector: q.connector,
    connectorLabel: CONNECTOR_LABELS[q.connector],
    schedule: scheduleText(q.schedule),
    scheduleHours: scheduleHoursOf(q.schedule),
    author: {
      id: q.author.id,
      displayName: q.author.displayName,
      initials: initials(q.author.displayName),
    },
    lastRunAt: q.lastRunAt ? new Date(q.lastRunAt) : undefined,
  };
}
