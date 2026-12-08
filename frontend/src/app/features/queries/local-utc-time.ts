import { formatDate } from '@angular/common';
import { Pipe, type PipeTransform } from '@angular/core';

const LOCALE = 'en';

/**
 * A Schedule time in the browser's local time, with its UTC time after it, as Schedules run in UTC:
 * "Dec 8, 15:37 (14:37 UTC)", or "Dec 9, 00:30 (Dec 8, 23:30 UTC)" when the UTC date differs. When the browser is
 * on UTC itself: "Dec 8, 14:37 UTC".
 */
export function localUtcTime(value: Date | string | number): string {
  const date = new Date(value);
  const local = formatDate(date, 'MMM d, HH:mm', LOCALE);
  const utc = formatDate(date, 'MMM d, HH:mm', LOCALE, 'UTC');
  if (local === utc) {
    return `${utc} UTC`;
  }
  const sameDay = formatDate(date, 'MMM d', LOCALE) === formatDate(date, 'MMM d', LOCALE, 'UTC');
  return `${local} (${sameDay ? formatDate(date, 'HH:mm', LOCALE, 'UTC') : utc} UTC)`;
}

/** `{{ run.scheduledFor | localUtcTime }}`: see `localUtcTime`. */
@Pipe({ name: 'localUtcTime' })
export class LocalUtcTimePipe implements PipeTransform {
  transform(value: Date | string | number | null | undefined): string {
    return value == null ? '' : localUtcTime(value);
  }
}
