import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideDownload, lucideLoaderCircle } from '@ng-icons/lucide';
import { HlmButton } from '@spartan-ng/helm/button';

/**
 * An outline button that starts an export (e.g. Observables as CSV). While `busy` it shows a spinner and
 * "Exporting…", is `aria-busy` and ignores clicks, so one export runs at a time. Presentational: the page
 * fetches and saves the file when `export` fires.
 */
@Component({
  selector: 'ui-export-button',
  imports: [NgIcon, HlmButton],
  providers: [provideIcons({ lucideDownload, lucideLoaderCircle })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'inline-flex' },
  template: `
    <button
      hlmBtn
      variant="outline"
      size="sm"
      type="button"
      [disabled]="disabled()"
      [attr.aria-busy]="busy() ? 'true' : null"
      [attr.aria-disabled]="busy() ? 'true' : null"
      [attr.title]="hint() || null"
      (click)="start()"
    >
      @if (busy()) {
        <ng-icon name="lucideLoaderCircle" size="16" class="animate-spin" aria-hidden="true" />
      } @else {
        <ng-icon name="lucideDownload" size="16" aria-hidden="true" />
      }
      {{ text() }}
    </button>
  `,
})
export class ExportButton {
  /** The button's text, e.g. "Export CSV". */
  readonly label = input('Export CSV');
  /** An export is running: spinner, "Exporting…", clicks ignored (the button keeps focus). */
  readonly busy = input(false);
  /** Nothing to export (e.g. an empty list). */
  readonly disabled = input(false);
  /** Optional tooltip, e.g. what the export contains. */
  readonly hint = input('');
  /** Fires on click while not busy or disabled. */
  readonly export = output<void>();

  protected readonly text = computed(() => (this.busy() ? 'Exporting…' : this.label()));

  protected start(): void {
    if (!this.busy() && !this.disabled()) {
      this.export.emit();
    }
  }
}
