import type { MockRun } from '../../mock/query-detail';

const DAY = 86_400_000;

export interface ExposureChange {
  /** Average Results per successful Run in the window before the event. */
  before: number;
  /** Average Results per successful Run in the window after the event. */
  after: number;
  /** Relative change in %, e.g. -42 for a 42% drop. */
  pct: number;
}

/**
 * Compares average Results per successful Run in the `windowDays` before an event with the
 * `windowDays` after it. Null when either window has no successful Runs (e.g. an event from today).
 */
export function exposureChange(
  runs: readonly MockRun[],
  at: Date,
  windowDays = 7,
): ExposureChange | null {
  const t = at.getTime();
  const span = windowDays * DAY;
  const average = (from: number, to: number) => {
    const inWindow = runs.filter(
      (r) =>
        r.status === 'succeeded' && r.startedAt.getTime() >= from && r.startedAt.getTime() < to,
    );
    return inWindow.length ? inWindow.reduce((n, r) => n + r.results, 0) / inWindow.length : null;
  };
  const before = average(t - span, t);
  const after = average(t, t + span);
  if (before === null || after === null || before === 0) {
    return null;
  }
  return { before, after, pct: Math.round(((after - before) / before) * 100) };
}
