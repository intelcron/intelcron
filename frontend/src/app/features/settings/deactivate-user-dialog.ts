import { ChangeDetectionStrategy, Component, output, signal, viewChild } from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import type { ApiError, User } from '../../data-access/users-api';

/**
 * Confirm deactivating a user. `open(user, isSelf)`; emits `confirm` and stays open until `close()` or
 * `fail()`. Presentational.
 */
@Component({
  selector: 'app-deactivate-user-dialog',
  imports: [HlmButtonImports, HlmDialogImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Deactivate {{ user()?.displayName }}?</h3>
          <p hlmDialogDescription>
            {{ isSelf() ? 'You are' : 'They are' }} signed out everywhere and cannot sign in, and
            open invitation or reset links stop working. Their Queries and other work stay. You can
            reactivate them at any time.
          </p>
        </hlm-dialog-header>
        @if (error()) {
          <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
        }
        <hlm-dialog-footer>
          <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
          <button hlmBtn variant="destructive" type="button" [disabled]="busy()" (click)="submit()">
            {{ busy() ? 'Deactivating…' : 'Deactivate' }}
          </button>
        </hlm-dialog-footer>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class DeactivateUserDialog {
  private readonly dialog = viewChild.required(HlmDialog);
  readonly confirm = output<User>();

  protected readonly user = signal<User | null>(null);
  protected readonly isSelf = signal(false);
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  open(user: User, isSelf: boolean): void {
    this.user.set(user);
    this.isSelf.set(isSelf);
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
    const user = this.user();
    if (user) {
      this.error.set('');
      this.busy.set(true);
      this.confirm.emit(user);
    }
  }
}
