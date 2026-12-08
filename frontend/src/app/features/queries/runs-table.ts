import { DatePipe, DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmTableImports } from '@spartan-ng/helm/table';
import type { MockRun } from '../../mock/query-detail';
import { formatDuration } from './format';
import { InfoTooltip } from 'ui';

/** Table of Runs, used on the Overview (recent) and Runs tabs. */
@Component({
  selector: 'app-runs-table',
  imports: [DatePipe, DecimalPipe, HlmTableImports, HlmBadgeImports, InfoTooltip],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div hlmTableContainer>
      <table hlmTable>
        <caption class="sr-only">
          {{
            caption()
          }}
        </caption>
        <thead hlmTHead>
          <tr hlmTr>
            <th hlmTh scope="col">Started</th>
            <th hlmTh scope="col">Status</th>
            <th hlmTh scope="col" class="text-right">Duration</th>
            <th hlmTh scope="col" class="text-right">Results</th>
            <th hlmTh scope="col" class="text-right">Unique</th>
            <th hlmTh scope="col" class="text-right" title="New Observables of the tracked types">
              New
            </th>
          </tr>
        </thead>
        <tbody hlmTBody>
          @for (run of runs(); track run.id) {
            <tr hlmTr>
              <td hlmTd class="whitespace-nowrap">{{ run.startedAt | date: 'MMM d, HH:mm' }}</td>
              <td hlmTd>
                @if (run.status === 'succeeded') {
                  <span hlmBadge variant="outline" class="text-success border-success/40"
                    >Succeeded</span
                  >
                } @else {
                  <span class="inline-flex items-center gap-1">
                    <span hlmBadge variant="destructive">Failed</span>
                    <ui-info-tooltip [text]="run.error" label="Why it failed" />
                  </span>
                }
              </td>
              <td hlmTd class="text-right tabular-nums">{{ formatDuration(run.durationMs) }}</td>
              <td hlmTd class="text-right tabular-nums">{{ run.results | number }}</td>
              <td hlmTd class="text-right tabular-nums">{{ run.unique | number }}</td>
              <td hlmTd class="text-right tabular-nums">
                @if (newOf()(run) > 0) {
                  <span class="text-success font-medium">+{{ newOf()(run) | number }}</span>
                } @else {
                  <span class="text-muted-foreground">0</span>
                }
              </td>
            </tr>
          }
        </tbody>
      </table>
    </div>
  `,
})
export class RunsTable {
  readonly runs = input.required<MockRun[]>();
  readonly caption = input('Runs');
  /** New Observables of a Run: tracked types only, without false positives (see `newObservablesWithoutFp`). */
  readonly newOf = input.required<(run: MockRun) => number>();
  protected readonly formatDuration = formatDuration;
}
