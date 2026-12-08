import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  inject,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import type { ApiError, Role } from '../../data-access/users-api';
import { RoleOptions } from './role-options';

export interface InviteRequest {
  email: string;
  displayName: string;
  role: Role;
}

/**
 * Invite a user with a role. `open()`; emits `invite` and stays open until the parent calls `close()` or
 * `fail(error)` (server errors show in the dialog, on the field they point at). Presentational.
 */
@Component({
  selector: 'app-invite-user-dialog',
  imports: [HlmButtonImports, HlmDialogImports, HlmInputImports, HlmLabelImports, RoleOptions],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Invite a user</h3>
          <p hlmDialogDescription>
            You get a one-time link, valid 7 days, to send them. With it they choose a password.
          </p>
        </hlm-dialog-header>
        <form class="grid gap-4" novalidate (submit)="$event.preventDefault(); submit()">
          <div class="grid gap-2">
            <label hlmLabel for="invite-email">Email</label>
            <input
              hlmInput
              id="invite-email"
              type="email"
              autocomplete="off"
              required
              [value]="email()"
              (input)="email.set(valueOf($event)); emailError.set('')"
              [attr.aria-invalid]="emailError() ? 'true' : null"
              [attr.aria-describedby]="emailError() ? 'invite-email-error' : null"
            />
            @if (emailError()) {
              <p id="invite-email-error" class="text-destructive text-sm">{{ emailError() }}</p>
            }
          </div>
          <div class="grid gap-2">
            <label hlmLabel for="invite-name"
              >Name <span class="text-muted-foreground font-normal">(optional)</span></label
            >
            <input
              hlmInput
              id="invite-name"
              autocomplete="off"
              maxlength="200"
              [value]="displayName()"
              (input)="displayName.set(valueOf($event))"
            />
          </div>
          <app-role-options [(value)]="role" />
          @if (error()) {
            <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
          }
          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="busy()">
              {{ busy() ? 'Inviting…' : 'Invite' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class InviteUserDialog {
  private readonly document = inject(DOCUMENT);
  private readonly dialog = viewChild.required(HlmDialog);
  readonly invite = output<InviteRequest>();

  protected readonly email = signal('');
  protected readonly displayName = signal('');
  protected readonly role = signal<Role>('analyst');
  protected readonly emailError = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  open(): void {
    this.email.set('');
    this.displayName.set('');
    this.role.set('analyst');
    this.emailError.set('');
    this.error.set('');
    this.busy.set(false);
    this.dialog().open();
  }

  close(): void {
    this.busy.set(false);
    this.dialog().close();
  }

  /** Shows a server error: on the email field when it points there, else under the form. */
  fail(e: ApiError): void {
    this.busy.set(false);
    if (e.pointer === '/email' || e.status === 409) {
      this.emailError.set(e.message);
      this.document.getElementById('invite-email')?.focus();
    } else {
      this.error.set(e.message);
    }
  }

  protected submit(): void {
    const email = this.email().trim();
    if (!email.includes('@')) {
      this.emailError.set('Enter a valid email address.');
      this.document.getElementById('invite-email')?.focus();
      return;
    }
    this.error.set('');
    this.busy.set(true);
    this.invite.emit({ email, displayName: this.displayName(), role: this.role() });
  }

  protected valueOf(event: Event): string {
    return (event.target as HTMLInputElement).value;
  }
}
