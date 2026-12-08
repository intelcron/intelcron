import { ChangeDetectionStrategy, Component, output, signal, viewChild } from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import type { ApiError } from '../../data-access/queries-api';

/**
 * Confirm deleting a Query (docs/PRODUCT.md: Query). `open(name)`; emits `confirm` and stays open until the
 * parent navigates away or calls `fail(error)`. Presentational.
 */
@Component({
  selector: 'app-delete-query-dialog',
  imports: [HlmButtonImports, HlmDialogImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Delete {{ name() }}?</h3>
          <p hlmDialogDescription>
            The Query stops running and disappears from the Queries overview; its page can no longer
            be opened. The Observables it found stay in the Observables overview. This cannot be
            undone.
          </p>
        </hlm-dialog-header>
        @if (error()) {
          <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
        }
        <hlm-dialog-footer>
          <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
          <button hlmBtn variant="destructive" type="button" [disabled]="busy()" (click)="submit()">
            {{ busy() ? 'Deleting…' : 'Delete Query' }}
          </button>
        </hlm-dialog-footer>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class DeleteQueryDialog {
  private readonly dialog = viewChild.required(HlmDialog);
  readonly confirm = output<void>();

  protected readonly name = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  open(name: string): void {
    this.name.set(name);
    this.error.set('');
    this.busy.set(false);
    this.dialog().open();
  }

  close(): void {
    this.busy.set(false);
    this.dialog().close();
  }

  fail(e: ApiError): void {
    this.busy.set(false);
    this.error.set(e.message);
  }

  protected submit(): void {
    this.busy.set(true);
    this.confirm.emit();
  }
}
