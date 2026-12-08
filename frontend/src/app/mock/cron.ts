/**
 * Minimal 5-field CRON support for custom Schedules (UTC): validation, matching, Runs per month and
 * next Run times. Supports `*`, numbers, ranges `a-b`, lists `a,b` and steps `*\/n` / `a-b/n`.
 * Day-of-week: 0–7 (0 and 7 are Sunday). When both day-of-month and day-of-week are restricted,
 * a day matches if either matches (standard CRON behaviour).
 *
 * `H`, `H/n`, `H(a-b)` and `H(a-b)/n` stand for values the server picks per Query from its id (ADR-0018). Here,
 * before the Query has an id, H takes the first value of its range, as the server does without an id: the Runs
 * per month are right; the times are not the Query's (see `isSpread`).
 */

const DAY = 86_400_000;

interface FieldSpec {
  name: string;
  min: number;
  max: number;
  /** What a plain H picks from (days of the month 1–28, days of the week 0–6), as on the server. */
  hMin: number;
  hMax: number;
}

const FIELDS: readonly FieldSpec[] = [
  { name: 'minute', min: 0, max: 59, hMin: 0, hMax: 59 },
  { name: 'hour', min: 0, max: 23, hMin: 0, hMax: 23 },
  { name: 'day of month', min: 1, max: 31, hMin: 1, hMax: 28 },
  { name: 'month', min: 1, max: 12, hMin: 1, hMax: 12 },
  { name: 'day of week', min: 0, max: 7, hMin: 0, hMax: 6 },
];

/** Whether a CRON expression has an H, so its times are picked per Query. */
export function isSpread(expression: string): boolean {
  return expression.includes('H');
}

function rangeError(spec: FieldSpec): string {
  return `${spec.name[0].toUpperCase()}${spec.name.slice(1)} must be between ${spec.min} and ${spec.max}.`;
}

/** The values an H part stands for before the Query has an id: from–to by step, starting at the range's start. */
function parseH(
  range: string,
  part: string,
  spec: FieldSpec,
  step: number,
  hasStep: boolean,
): [number, number] | string {
  let [lo, hi] = [spec.hMin, spec.hMax];
  if (range !== 'H') {
    const m = /^H\((\d+)-(\d+)\)$/.exec(range);
    if (!m) {
      return `"${part}" is not valid in ${spec.name}: use H, H/n, H(a-b) or H(a-b)/n.`;
    }
    [lo, hi] = [Number(m[1]), Number(m[2])];
    if (lo < spec.min || hi > spec.max || lo > hi) {
      return rangeError(spec);
    }
  }
  if (!hasStep) {
    return [lo, lo];
  }
  const size = hi - lo + 1;
  if (step > size) {
    return `The step in "${part}" is larger than ${spec.name} allows (at most ${size}).`;
  }
  return [lo, hi];
}

export interface ParsedCron {
  minutes: Set<number>;
  hours: Set<number>;
  daysOfMonth: Set<number>;
  months: Set<number>;
  daysOfWeek: Set<number>;
  domRestricted: boolean;
  dowRestricted: boolean;
}

export type CronResult = { ok: true; cron: ParsedCron } | { ok: false; error: string };

function parseField(raw: string, spec: FieldSpec): Set<number> | string {
  const values = new Set<number>();
  for (const part of raw.split(',')) {
    const [range, stepText] = part.split('/');
    const step = stepText === undefined ? 1 : Number(stepText);
    if (!Number.isInteger(step) || step < 1) {
      return `Invalid step "${part}" in ${spec.name}.`;
    }
    let from: number;
    let to: number;
    if (range.startsWith('H')) {
      const h = parseH(range, part, spec, step, stepText !== undefined);
      if (typeof h === 'string') {
        return h;
      }
      [from, to] = h;
    } else if (range === '*') {
      [from, to] = [spec.min, spec.max];
    } else if (/^\d+-\d+$/.test(range)) {
      [from, to] = range.split('-').map(Number);
    } else if (/^\d+$/.test(range)) {
      from = Number(range);
      to = stepText === undefined ? from : spec.max;
    } else {
      return `"${part}" is not valid in ${spec.name}.`;
    }
    if (from < spec.min || to > spec.max || from > to) {
      return rangeError(spec);
    }
    for (let v = from; v <= to; v += step) {
      values.add(v);
    }
  }
  return values;
}

export function parseCron(expression: string): CronResult {
  const parts = expression.trim().split(/\s+/).filter(Boolean);
  if (parts.length !== 5) {
    return {
      ok: false,
      error: `A CRON expression has 5 fields (minute hour day-of-month month day-of-week); this one has ${parts.length}.`,
    };
  }
  const sets: Set<number>[] = [];
  for (let i = 0; i < 5; i++) {
    const result = parseField(parts[i], FIELDS[i]);
    if (typeof result === 'string') {
      return { ok: false, error: result };
    }
    sets.push(result);
  }
  const daysOfWeek = new Set([...sets[4]].map((d) => (d === 7 ? 0 : d)));
  return {
    ok: true,
    cron: {
      minutes: sets[0],
      hours: sets[1],
      daysOfMonth: sets[2],
      months: sets[3],
      daysOfWeek,
      domRestricted: parts[2] !== '*',
      dowRestricted: parts[4] !== '*',
    },
  };
}

function dayMatches(cron: ParsedCron, day: Date): boolean {
  if (!cron.months.has(day.getUTCMonth() + 1)) return false;
  const dom = cron.daysOfMonth.has(day.getUTCDate());
  const dow = cron.daysOfWeek.has(day.getUTCDay());
  if (cron.domRestricted && cron.dowRestricted) return dom || dow;
  if (cron.domRestricted) return dom;
  if (cron.dowRestricted) return dow;
  return true;
}

/** Number of Runs in `days` days starting at the UTC day of `from` (default: 30 days ≈ a month). */
export function cronRunsIn(cron: ParsedCron, from: Date, days = 30): number {
  const start = Math.floor(from.getTime() / DAY) * DAY;
  const perMatchingDay = cron.minutes.size * cron.hours.size;
  let runs = 0;
  for (let i = 0; i < days; i++) {
    if (dayMatches(cron, new Date(start + i * DAY))) runs += perMatchingDay;
  }
  return runs;
}

/** The next `count` Run times after `from` (within a year). */
export function nextCronRuns(cron: ParsedCron, from: Date, count = 3): Date[] {
  const result: Date[] = [];
  const start = Math.floor(from.getTime() / DAY) * DAY;
  const hours = [...cron.hours].sort((a, b) => a - b);
  const minutes = [...cron.minutes].sort((a, b) => a - b);
  for (let i = 0; i < 366 && result.length < count; i++) {
    const day = start + i * DAY;
    if (!dayMatches(cron, new Date(day))) continue;
    for (const h of hours) {
      for (const m of minutes) {
        const t = day + h * 3_600_000 + m * 60_000;
        if (t > from.getTime()) {
          result.push(new Date(t));
          if (result.length === count) return result;
        }
      }
    }
  }
  return result;
}
