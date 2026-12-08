import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  signal,
} from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideChevronDown } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';

let nextId = 0;

/**
 * Text that may be long, shown collapsed after `maxLines` lines or `maxChars` characters (whichever comes first)
 * with an ellipsis, and a chevron button that expands and collapses it. Whitespace and newlines are kept. Short text
 * shows in full, without a button. Style the block (background, padding) with classes on the host.
 */
@Component({
  selector: 'ui-expandable-text',
  imports: [NgIcon, HlmButtonImports],
  providers: [provideIcons({ lucideChevronDown })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'flex min-w-0 items-start gap-1' },
  template: `
    @if (mono()) {
      <code [id]="textId" class="min-w-0 flex-1 font-mono break-words whitespace-pre-wrap">{{
        shown()
      }}</code>
    } @else {
      <span [id]="textId" class="min-w-0 flex-1 break-words whitespace-pre-wrap">{{
        shown()
      }}</span>
    }
    @if (overflows()) {
      <button
        hlmBtn
        variant="ghost"
        size="icon-xs"
        type="button"
        class="-my-0.5 shrink-0"
        [attr.aria-label]="label()"
        [attr.aria-expanded]="expanded()"
        [attr.aria-controls]="textId"
        [title]="expanded() ? 'Collapse' : 'Expand'"
        (click)="expanded.set(!expanded())"
      >
        <ng-icon
          name="lucideChevronDown"
          aria-hidden="true"
          class="motion-safe:transition-transform"
          [class.rotate-180]="expanded()"
        />
      </button>
    }
  `,
})
export class ExpandableText {
  readonly text = input.required<string>();
  /** Accessible name of the toggle button, e.g. "Full query string"; `aria-expanded` gives its state. */
  readonly label = input('Full text');
  /** Collapsed: at most this many characters. */
  readonly maxChars = input(160);
  /** Collapsed: at most this many lines. */
  readonly maxLines = input(2);
  /** Monospace in a `code` element, for query strings and other code. */
  readonly mono = input(false, { transform: booleanAttribute });
  /** Expanded (true) or collapsed (false, the default). */
  readonly expanded = signal(false);

  protected readonly textId = `ui-expandable-text-${++nextId}`;

  private readonly collapsedText = computed(() => {
    const lines = this.text().split('\n').slice(0, Math.max(1, this.maxLines())).join('\n');
    return lines.slice(0, Math.max(1, this.maxChars()));
  });
  protected readonly overflows = computed(() => this.collapsedText() !== this.text());
  protected readonly shown = computed(() =>
    this.overflows() && !this.expanded() ? this.collapsedText().trimEnd() + '…' : this.text(),
  );
}
