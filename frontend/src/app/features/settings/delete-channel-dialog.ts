import { ChangeDetectionStrategy, Component, output, signal, viewChild } from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import type { ApiError, Channel } from '../../data-access/channels-api';

/**
 * Confirm deleting a Channel. `open(channel)`; emits `confirm` and stays open until the parent calls `close()`
 * or `fail(error)` (e.g. "2 Alert rules use this Channel"). Presentational.
 */
@Component({
  selector: 'app-delete-channel-dialog',
  imports: [HlmButtonImports, HlmDialogImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Delete {{ channel()?.name }}?</h3>
          <p hlmDialogDescription>
            The Channel is removed for the whole Organization. This cannot be undone.
          </p>
        </hlm-dialog-header>
        @if (error()) {
          <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
        }
        <hlm-dialog-footer>
          <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
          <button hlmBtn variant="destructive" type="button" [disabled]="busy()" (click)="submit()">
            {{ busy() ? 'Deleting…' : 'Delete Channel' }}
          </button>
        </hlm-dialog-footer>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class DeleteChannelDialog {
  private readonly dialog = viewChild.required(HlmDialog);
  readonly confirm = output<Channel>();

  protected readonly channel = signal<Channel | undefined>(undefined);
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  open(channel: Channel): void {
    this.channel.set(channel);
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
    const c = this.channel();
    if (c) {
      this.busy.set(true);
      this.confirm.emit(c);
    }
  }
}
