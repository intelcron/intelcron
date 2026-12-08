import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideCircleAlert, lucideLoaderCircle } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmSkeletonImports } from '@spartan-ng/helm/skeleton';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { OBSERVABLE_TYPE_LABELS } from '../../mock/query-detail';
import { formatDuration } from '../queries/format';
import { formatQuota, type TestSearchStatus, type TestSearchView } from './test-search-state';

/**
 * Outcome of a Test search, the same on Home and Create Query: running, error, or totals (Results, quota
 * used, duration, Observables per type) and the first Results. Presentational.
 */
@Component({
  selector: 'app-test-search-result',
  imports: [DecimalPipe, NgIcon, HlmBadgeImports, HlmSkeletonImports, HlmTableImports],
  providers: [provideIcons({ lucideCircleAlert, lucideLoaderCircle })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div aria-live="polite" [attr.aria-busy]="status() === 'running'">
      @switch (status()) {
        @case ('running') {
          <p class="text-muted-foreground mb-3 flex items-center gap-2 text-sm">
            <ng-icon name="lucideLoaderCircle" class="animate-spin" aria-hidden="true" />Running
            test search…
          </p>
          <div class="space-y-2" aria-hidden="true">
            <div hlmSkeleton class="h-14 w-full"></div>
            <div hlmSkeleton class="h-40 w-full"></div>
          </div>
        }
        @case ('error') {
          <p
            role="alert"
            class="border-destructive/40 text-destructive flex items-start gap-2 rounded-md border px-4 py-3 text-sm"
          >
            <ng-icon name="lucideCircleAlert" class="mt-0.5 shrink-0" aria-hidden="true" />{{
              error()
            }}
          </p>
        }
        @case ('done') {
          @if (result(); as r) {
            <div class="space-y-4">
              <h3 class="sr-only">Test search result</h3>
              <dl class="grid grid-cols-2 gap-3 sm:grid-cols-4">
                <div class="rounded-md border px-3 py-2">
                  <dt class="text-muted-foreground text-xs">Results</dt>
                  <dd class="text-lg font-semibold tabular-nums">{{ r.totalResults | number }}</dd>
                </div>
                <div class="rounded-md border px-3 py-2">
                  <dt class="text-muted-foreground text-xs">Quota used</dt>
                  @if (r.quota.used !== undefined) {
                    <dd class="text-lg font-semibold">
                      {{ formatQuota(r.quota.used, r.quotaUnit) }}
                    </dd>
                  } @else {
                    <dd class="text-lg font-semibold">
                      ≈ {{ formatQuota(r.quota.estimate, r.quotaUnit) }}
                    </dd>
                    <dd class="text-muted-foreground text-xs">
                      estimate; {{ r.connectorName }} does not report usage
                    </dd>
                  }
                </div>
                <div class="rounded-md border px-3 py-2">
                  <dt class="text-muted-foreground text-xs">Duration</dt>
                  <dd class="text-lg font-semibold tabular-nums">
                    {{ formatDuration(r.durationMs) }}
                  </dd>
                </div>
                <div class="rounded-md border px-3 py-2">
                  <dt class="text-muted-foreground text-xs">Observables found</dt>
                  <dd class="mt-1 flex flex-wrap gap-1">
                    @for (c of foundObservables(r); track c.type) {
                      <span hlmBadge variant="secondary"
                        >{{ observableLabels[c.type] }} {{ c.count | number }}</span
                      >
                    } @empty {
                      <span class="text-muted-foreground text-sm">None</span>
                    }
                  </dd>
                </div>
              </dl>
              <div hlmTableContainer>
                <table hlmTable>
                  <caption class="text-muted-foreground mb-2 text-left text-xs [caption-side:top]">
                    First
                    {{
                      r.sample.length
                    }}
                    of
                    {{
                      r.totalResults | number
                    }}
                    Results from
                    {{
                      r.connectorName
                    }}, with
                    {{
                      keyUsedLabels[r.keyUsed]
                    }}. Not saved: Test searches store no Results, Observables or Runs.
                  </caption>
                  <thead hlmTHead>
                    <tr hlmTr>
                      <th hlmTh scope="col">Indicator</th>
                      <th hlmTh scope="col">Context</th>
                    </tr>
                  </thead>
                  <tbody hlmTBody>
                    @for (row of r.sample; track $index) {
                      <tr hlmTr>
                        <td hlmTd class="max-w-80 truncate font-mono text-xs">
                          {{ row.indicator }}
                        </td>
                        <td hlmTd class="text-muted-foreground">{{ row.context }}</td>
                      </tr>
                    }
                  </tbody>
                </table>
              </div>
            </div>
          }
        }
      }
    </div>
  `,
})
export class TestSearchResultView {
  readonly status = input.required<TestSearchStatus>();
  readonly result = input<TestSearchView | null>(null);
  readonly error = input<string | null>(null);

  protected readonly observableLabels = OBSERVABLE_TYPE_LABELS;
  protected readonly formatQuota = formatQuota;
  protected readonly keyUsedLabels: Record<TestSearchView['keyUsed'], string> = {
    personal: 'your own API key',
    env: 'the Organization API key',
    stored: 'the Organization API key',
  };

  /** Observable types with at least one Observable. */
  protected foundObservables(r: TestSearchView): TestSearchView['observableCounts'] {
    return r.observableCounts.filter((c) => c.count > 0);
  }
  protected readonly formatDuration = formatDuration;
}
