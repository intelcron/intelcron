import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { AssetMatchesTab } from '../assets/asset-matches-tab';
import { QueryContext } from './query-context';

/** Assets tab: the Assets this Query's Observables match, with a CSV export. */
@Component({
  selector: 'app-query-assets',
  imports: [AssetMatchesTab, HlmCardImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (ctx.isMock()) {
      <section hlmCard>
        <div hlmCardContent class="text-muted-foreground pt-6 text-sm">
          Example Queries are not matched against Assets.
        </div>
      </section>
    } @else {
      <app-asset-matches-tab scope="query" [id]="queryId()" />
    }
  `,
})
export class QueryAssets {
  /** Route param `:queryId` (withComponentInputBinding). */
  readonly queryId = input('');
  protected readonly ctx = inject(QueryContext);
}
