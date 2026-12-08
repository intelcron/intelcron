import { ChangeDetectionStrategy, Component, output, signal, viewChild } from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import type { ApiError, Role, User } from '../../data-access/users-api';
import { RoleOptions } from './role-options';

/**
 * Change a user's role. `open(user, isSelf)`; emits `roleChange` and stays open until `close()` or `fail()`.
 * A role change ends the user's sessions (ADR-0010). Presentational.
 */
@Component({
  selector: 'app-change-role-dialog',
  imports: [HlmButtonImports, HlmDialogImports, RoleOptions],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Change role of {{ user()?.displayName }}</h3>
          <p hlmDialogDescription>
            @if (isSelf()) {
              This is your own account: you are signed out and sign in again with the new role.
            } @else {
              They are signed out everywhere and sign in again with the new role.
            }
          </p>
        </hlm-dialog-header>
        <form class="grid gap-4" (submit)="$event.preventDefault(); submit()">
          <app-role-options [(value)]="role" />
          @if (error()) {
            <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
          }
          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="busy() || role() === user()?.role">
              {{ busy() ? 'Saving…' : 'Change role' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class ChangeRoleDialog {
  private readonly dialog = viewChild.required(HlmDialog);
  readonly roleChange = output<{ user: User; role: Role }>();

  protected readonly user = signal<User | null>(null);
  protected readonly isSelf = signal(false);
  protected readonly role = signal<Role>('viewer');
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  open(user: User, isSelf: boolean): void {
    this.user.set(user);
    this.isSelf.set(isSelf);
    this.role.set(user.role);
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
    if (!user || this.role() === user.role) {
      return;
    }
    this.error.set('');
    this.busy.set(true);
    this.roleChange.emit({ user, role: this.role() });
  }
}
