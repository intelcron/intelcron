import type { Schedule } from '../../data-access/queries-api';

/**
 * Preset Schedules in the API (most to least frequent) with their labels and interval. Each runs at a time picked
 * per Query within its interval (ADR-0018), so Queries on the same preset do not all run at once.
 */
export const SCHEDULE_PRESETS = [
  { value: 'every-30-minutes', label: 'Every 30 minutes', hours: 0.5 },
  { value: 'hourly', label: 'Hourly', hours: 1 },
  { value: 'every-2-hours', label: 'Every 2 hours', hours: 2 },
  { value: 'every-4-hours', label: 'Every 4 hours', hours: 4 },
  { value: 'every-6-hours', label: 'Every 6 hours', hours: 6 },
  { value: 'every-8-hours', label: 'Every 8 hours', hours: 8 },
  { value: 'every-12-hours', label: 'Every 12 hours', hours: 12 },
  { value: 'daily', label: 'Daily', hours: 24 },
  { value: 'weekly', label: 'Weekly', hours: 168 },
] as const;

/** "Daily", or "Custom (0 6 * * 1-5)" for a CRON Schedule. */
export function scheduleText(s: Schedule): string {
  if (s.kind === 'cron') {
    return `Custom (${s.value})`;
  }
  return SCHEDULE_PRESETS.find((p) => p.value === s.value)?.label ?? s.value;
}

/** Interval in hours for sorting (custom Schedules sort last). */
export function scheduleHoursOf(s: Schedule): number {
  return s.kind === 'preset'
    ? (SCHEDULE_PRESETS.find((p) => p.value === s.value)?.hours ?? 24)
    : 1000;
}

/** The API preset value for a label shown on Create Query ("Daily" → "daily"). */
export function presetValue(label: string): string | undefined {
  return SCHEDULE_PRESETS.find((p) => p.label === label)?.value;
}
