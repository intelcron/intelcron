import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideLoaderCircle } from '@ng-icons/lucide';
import type { Run } from '../../data-access/queries-api';
import { ACTIVE_RUN_STATUSES } from './query-context';
import { formatDuration } from './format';
import { InfoTooltip } from 'ui';
import { LocalUtcTimePipe } from './local-utc-time';

const STATUS_LABELS: Record<Run['status'], string> = {
  queued: 'Queued',
  fetching: 'Fetching',
  extracting: 'Extracting',
  succeeded: 'Succeeded',
  failed: 'Failed',
  skipped: 'Skipped',
};

/**
 * A Query's Runs from the API (newest first): when, status, Results (of the platform's total, capped at Max
 * results), unique and new Observables (complete Runs only; new = of the Tracked Observable types), pages, quota used,
 * duration, and why a Run failed or was skipped (an info icon with the reason in a tooltip). Presentational.
 */
@Component({
  selector: 'app-query-runs-list',
  imports: [DecimalPipe, LocalUtcTimePipe, NgIcon, HlmBadgeImports, HlmTableImports, InfoTooltip],
  providers: [provideIcons({ lucideLoaderCircle })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div hlmTableContainer>
      <table hlmTable>
        <caption class="sr-only">
          Runs
        </caption>
        <thead hlmTHead>
          <tr hlmTr>
            <th hlmTh scope="col">Scheduled for</th>
            <th hlmTh scope="col">Status</th>
            <th hlmTh scope="col" class="text-right">Results</th>
            <th hlmTh scope="col" class="text-right">Unique Observables</th>
            <th hlmTh scope="col" class="text-right">New Observables</th>
            <th hlmTh scope="col" class="text-right">Pages</th>
            <th hlmTh scope="col" class="text-right">Quota used</th>
            <th hlmTh scope="col">Duration</th>
            <th hlmTh scope="col">Details</th>
          </tr>
        </thead>
        <tbody hlmTBody>
          @for (run of runs(); track run.id) {
            <tr hlmTr>
              <td hlmTd class="whitespace-nowrap">
                {{ run.scheduledFor | localUtcTime }}
              </td>
              <td hlmTd>
                <span
                  hlmBadge
                  variant="outline"
                  [class.text-success]="run.status === 'succeeded'"
                  [class.border-success/40]="run.status === 'succeeded'"
                  [class.text-destructive]="run.status === 'failed'"
                  [class.border-destructive/40]="run.status === 'failed'"
                >
                  @if (isActive(run)) {
                    <ng-icon
                      name="lucideLoaderCircle"
                      size="12"
                      class="motion-safe:animate-spin"
                      aria-hidden="true"
                    />
                  }
                  {{ statusLabels[run.status] }}{{ run.partial ? ' (partial)' : '' }}</span
                >
                @if (run.trigger === 'manual') {
                  <span hlmBadge variant="secondary" class="ml-1">Run now</span>
                }
              </td>
              <td hlmTd class="text-right whitespace-nowrap tabular-nums">
                {{ run.results | number }}
                @if (run.totalAvailable !== null && run.totalAvailable > run.results) {
                  <span class="text-muted-foreground">of {{ run.totalAvailable | number }}</span>
                }
                @if (run.capped) {
                  <span
                    hlmBadge
                    variant="secondary"
                    class="ml-1"
                    title="Stopped at the Query's Max results"
                    >Capped</span
                  >
                }
              </td>
              <td hlmTd class="text-right tabular-nums">
                {{ counted(run, run.uniqueObservables) }}
              </td>
              <td hlmTd class="text-right tabular-nums">{{ counted(run, run.newObservables) }}</td>
              <td hlmTd class="text-right tabular-nums">{{ run.pagesDone }}</td>
              <td hlmTd class="text-right tabular-nums">{{ run.quotaUsed | number }}</td>
              <td hlmTd class="text-muted-foreground whitespace-nowrap">{{ duration(run) }}</td>
              <td hlmTd>
                <ui-info-tooltip [text]="run.errorReason" label="Details" />
              </td>
            </tr>
          }
        </tbody>
      </table>
    </div>
  `,
})
export class QueryRunsList {
  readonly runs = input.required<readonly Run[]>();
  protected readonly statusLabels = STATUS_LABELS;

  private readonly numbers = new Intl.NumberFormat('en');

  protected isActive(run: Run): boolean {
    return ACTIVE_RUN_STATUSES.includes(run.status);
  }

  /** Observable counts exist only for complete Runs; others show a dash. */
  protected counted(run: Run, n: number): string {
    return run.status === 'succeeded' ? this.numbers.format(n) : '–';
  }

  protected duration(run: Run): string {
    if (!run.startedAt) {
      return '–';
    }
    const end = run.finishedAt ? Date.parse(run.finishedAt) : Date.now();
    return formatDuration(Math.max(0, end - Date.parse(run.startedAt)));
  }
}
