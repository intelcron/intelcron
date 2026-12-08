import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { provideIcons } from '@ng-icons/core';
import { lucideHistory } from '@ng-icons/lucide';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { NextRunText } from './next-run-text';
import { QueryContext } from './query-context';
import { QueryEmptyState } from './query-empty-state';
import { QueryRunsList } from './query-runs-list';
import { scheduleText } from './schedules';

/** Runs tab of a real Query: its latest Runs, or an empty state with when the first one is queued. */
@Component({
  selector: 'app-live-query-runs',
  imports: [DecimalPipe, HlmCardImports, QueryEmptyState, QueryRunsList, NextRunText],
  providers: [provideIcons({ lucideHistory })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section hlmCard aria-labelledby="all-runs-title">
      <div hlmCardHeader>
        <h3 hlmCardTitle id="all-runs-title">Runs</h3>
        <p hlmCardDescription>
          @if (ctx.runTotal(); as total) {
            {{ total | number }} Runs · {{ failed() }} failed · {{ schedule() }} · showing the
            latest
            {{ ctx.runs().length }}
          } @else {
            {{ schedule() }}
          }
        </p>
      </div>
      <div hlmCardContent>
        @if (ctx.runs().length) {
          <app-query-runs-list [runs]="ctx.runs()" />
        } @else {
          <app-query-empty-state icon="lucideHistory" title="No Runs yet">
            Each Run fetches up to {{ query()?.maxResults ?? 0 | number }} Results and records their
            Observables and the quota used.
            <app-next-run-text [query]="query()" />
          </app-query-empty-state>
        }
      </div>
    </section>
  `,
})
export class LiveQueryRuns {
  protected readonly ctx = inject(QueryContext);
  protected readonly query = computed(() =>
    this.ctx.query.hasValue() ? this.ctx.query.value() : undefined,
  );
  protected readonly failed = computed(
    () => this.ctx.runs().filter((r) => r.status === 'failed').length,
  );
  protected readonly schedule = computed(() => {
    const q = this.query();
    return q ? scheduleText(q.schedule) : '';
  });
}
