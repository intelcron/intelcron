import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { AssetMatchesTab } from '../assets/asset-matches-tab';
import { UnifiedViewContext } from './unified-view-context';

/** Assets tab: the Assets the member Queries' Observables match, with a CSV export. */
@Component({
  selector: 'app-unified-view-assets',
  imports: [AssetMatchesTab, HlmCardImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (ctx.isMock()) {
      <section hlmCard>
        <div hlmCardContent class="text-muted-foreground pt-6 text-sm">
          Example Unified views are not matched against Assets.
        </div>
      </section>
    } @else {
      <app-asset-matches-tab scope="view" [id]="viewId()" />
    }
  `,
})
export class UnifiedViewAssets {
  /** Route param `:viewId` (withComponentInputBinding). */
  readonly viewId = input('');
  protected readonly ctx = inject(UnifiedViewContext);
}
