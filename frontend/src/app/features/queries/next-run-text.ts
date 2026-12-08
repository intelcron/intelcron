import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import type { Query } from '../../data-access/queries-api';
import { LocalUtcTimePipe } from './local-utc-time';

/** One sentence on when the Query runs next (local time, with UTC): queued time, paused, or no Run within a year. */
@Component({
  selector: 'app-next-run-text',
  imports: [LocalUtcTimePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (query(); as q) {
      @if (q.status === 'paused') {
        This Query is paused, so it does not run.
      } @else if (q.nextRunAt) {
        The next Run is queued
        <time [attr.datetime]="q.nextRunAt">{{ q.nextRunAt | localUtcTime }}</time>.
      } @else {
        This Schedule has no Run within the next year.
      }
    }
  `,
})
export class NextRunText {
  readonly query = input<Query | undefined>();
}
