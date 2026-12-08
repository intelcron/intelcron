import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { CONNECTOR_LABELS } from '../../mock/query-tree';
import type { ConnectorId } from '../../mock/query-tree';

/** One member Query's contribution to a Unified view (mock and API data both fit). */
export interface ContributionItem {
  query: { id: string; name: string; connector: ConnectorId };
  /** Distinct Observables this member found. */
  found: number;
  /** Of which no other member found. */
  unique: number;
}

/**
 * "Who found what": one bar per member Query, split into Observables only it found and Observables other members
 * also found. Plain token-coloured bars with the numbers as text (no chart needed). Presentational.
 */
@Component({
  selector: 'app-contribution-bars',
  imports: [RouterLink, HlmBadgeImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div
      class="text-muted-foreground mb-4 flex flex-wrap gap-x-4 gap-y-1 text-xs"
      aria-hidden="true"
    >
      <span class="flex items-center gap-1.5"
        ><span class="size-2 rounded-full" style="background: var(--chart-3)"></span>Only this
        Query</span
      >
      <span class="flex items-center gap-1.5"
        ><span class="size-2 rounded-full" style="background: var(--chart-2)"></span>Also found by
        others</span
      >
    </div>
    <ul class="space-y-4">
      @for (c of items(); track c.query.id) {
        <li class="space-y-1.5">
          <div class="flex items-center justify-between gap-3 text-sm">
            <span class="flex min-w-0 items-center gap-2">
              <span hlmBadge variant="outline" class="shrink-0">{{
                connectorLabels[c.query.connector]
              }}</span>
              <a
                [routerLink]="['/queries', c.query.id]"
                class="truncate font-medium underline-offset-4 hover:underline"
                >{{ c.query.name }}</a
              >
            </span>
            <span class="text-muted-foreground shrink-0 tabular-nums"
              >{{ c.found }} Observables</span
            >
          </div>
          <div class="bg-muted flex h-2.5 overflow-hidden rounded-full" aria-hidden="true">
            <div
              class="h-full"
              style="background: var(--chart-3)"
              [style.width.%]="pct(c.unique)"
            ></div>
            <div
              class="h-full"
              style="background: var(--chart-2)"
              [style.width.%]="pct(c.found - c.unique)"
            ></div>
          </div>
          <p class="text-muted-foreground text-xs tabular-nums">
            {{ c.unique }} only here · {{ c.found - c.unique }} also found by others
          </p>
        </li>
      }
    </ul>
  `,
})
export class ContributionBars {
  readonly items = input.required<readonly ContributionItem[]>();

  protected readonly connectorLabels = CONNECTOR_LABELS;
  private readonly max = computed(() => Math.max(1, ...this.items().map((c) => c.found)));

  protected pct(n: number): number {
    return (n / this.max()) * 100;
  }
}
