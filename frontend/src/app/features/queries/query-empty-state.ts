import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { NgIcon } from '@ng-icons/core';
import { HlmEmptyImports } from '@spartan-ng/helm/empty';

/**
 * The Query page's empty state inside a card: icon, title (an h4 under the card's h3) and projected
 * description. Built on the Spartan helm empty primitive; icons are provided by the host component.
 */
@Component({
  selector: 'app-query-empty-state',
  imports: [NgIcon, HlmEmptyImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div hlmEmpty class="gap-3 p-6 md:p-8">
      <div hlmEmptyHeader>
        <div hlmEmptyMedia variant="icon">
          <ng-icon [name]="icon()" aria-hidden="true" />
        </div>
        <h4 hlmEmptyTitle class="text-base">{{ title() }}</h4>
        <div hlmEmptyDescription><ng-content /></div>
      </div>
      <ng-content select="[emptyActions]" />
    </div>
  `,
})
export class QueryEmptyState {
  readonly icon = input.required<string>();
  readonly title = input.required<string>();
}
