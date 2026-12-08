import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideInfo } from '@ng-icons/lucide';
import { HlmTooltipImports } from '@spartan-ng/helm/tooltip';

/**
 * An info icon that shows longer text (e.g. why a Run failed) in a tooltip, in place of the text itself.
 * The icon is a button, so the tooltip opens on hover and on keyboard focus, closes on Escape and blur, and
 * describes the button (`aria-describedby`) while open (Spartan tooltip). Renders nothing without text.
 */
@Component({
  selector: 'ui-info-tooltip',
  imports: [NgIcon, HlmTooltipImports],
  providers: [provideIcons({ lucideInfo })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'inline-flex align-middle' },
  template: `
    @if (text(); as t) {
      <button
        type="button"
        class="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex size-6 cursor-help items-center justify-center rounded-md outline-none focus-visible:ring-3"
        [attr.aria-label]="label()"
        [hlmTooltip]="t"
      >
        <ng-icon name="lucideInfo" size="16" aria-hidden="true" />
      </button>
    }
  `,
})
export class InfoTooltip {
  /** The text shown in the tooltip; nothing renders when empty, null or undefined. */
  readonly text = input<string | null | undefined>();
  /** Accessible name of the icon button, e.g. "Details"; the text itself describes it while shown. */
  readonly label = input('Details');
}
