import { LiveQueryRuns } from './live-query-runs';
import { QueryContext } from './query-context';
import { ChangeDetectionStrategy, Component, computed, input, inject } from '@angular/core';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { getMockQueryDetail } from '../../mock/query-detail';
import { trackedTypes } from '../../mock/tracked-types';
import { newObservablesWithoutFp } from '../../mock/false-positives';
import { RunsTable } from './runs-table';

/** Runs tab: every Run of this Query with timing, counts and outcome. */
@Component({
  selector: 'app-query-runs',
  imports: [LiveQueryRuns, HlmCardImports, RunsTable],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (detail(); as d) {
      <section hlmCard aria-labelledby="all-runs-title">
        <div hlmCardHeader>
          <h3 hlmCardTitle id="all-runs-title">Runs</h3>
          <p hlmCardDescription>
            {{ d.runs.length }} Runs · {{ failedCount() }} failed ·
            {{ d.query.schedule.toLowerCase() }} · showing the latest {{ shownRuns().length }}
          </p>
        </div>
        <div hlmCardContent>
          <app-runs-table [runs]="shownRuns()" [newOf]="newOf()" caption="Latest runs" />
        </div>
      </section>
    } @else if (!ctx.isMock()) {
      <app-live-query-runs />
    }
  `,
})
export class QueryRuns {
  readonly queryId = input('');
  protected readonly ctx = inject(QueryContext);
  protected readonly detail = computed(() => getMockQueryDetail(this.queryId()));
  /** Until the table gets paging (TanStack Table), show the latest 50. */
  protected readonly shownRuns = computed(() => this.detail()?.runs.slice(0, 50) ?? []);
  protected readonly tracked = computed(() => {
    const q = this.detail()?.query;
    return q ? trackedTypes(q) : [];
  });
  /** New Observables per Run: tracked types, without false positives. */
  protected readonly newOf = computed(() => {
    const d = this.detail();
    return d ? newObservablesWithoutFp(d, this.tracked()) : () => 0;
  });
  protected readonly failedCount = computed(
    () => this.detail()?.runs.filter((r) => r.status === 'failed').length ?? 0,
  );
}
