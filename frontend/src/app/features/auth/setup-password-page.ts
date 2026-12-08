import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { AuthError, AuthService } from '../../data-access/auth';

/** Password rules (docs/PRODUCT.md, User): 15–128 characters, no composition rules. */
export const MIN_PASSWORD_LENGTH = 15;
export const MAX_PASSWORD_LENGTH = 128;

/**
 * Set a password with a one-time link (e.g. from `intelcron create-admin`). The token is in the URL
 * fragment (#token=…), so it is never sent to the server in the page request or in Referer headers.
 */
@Component({
  selector: 'app-setup-password-page',
  imports: [RouterLink, HlmButtonImports, HlmCardImports, HlmInputImports, HlmLabelImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'bg-muted/40 flex min-h-dvh items-center justify-center p-4' },
  template: `
    <main class="w-full max-w-sm">
      <section hlmCard aria-labelledby="setup-title">
        <div hlmCardHeader>
          <h1 hlmCardTitle id="setup-title">Set your password</h1>
          <p hlmCardDescription>
            Choose a password of at least {{ min }} characters. A few unrelated words work well.
          </p>
        </div>
        <div hlmCardContent>
          @if (!token()) {
            <p role="alert" class="text-destructive text-sm">
              This link is incomplete. Open the full link you received, or ask an Admin for a new
              one.
            </p>
          } @else {
            <form class="grid gap-4" (submit)="$event.preventDefault(); submit()">
              <div class="grid gap-2">
                <label hlmLabel for="setup-password">New password</label>
                <input
                  hlmInput
                  id="setup-password"
                  type="password"
                  autocomplete="new-password"
                  aria-describedby="setup-password-hint"
                  [attr.maxlength]="max"
                  [value]="password()"
                  (input)="password.set(valueOf($event))"
                />
                <p
                  id="setup-password-hint"
                  class="text-muted-foreground text-xs"
                  aria-live="polite"
                >
                  {{ length() }} / {{ min }} characters minimum
                </p>
              </div>
              <div class="grid gap-2">
                <label hlmLabel for="setup-confirm">Repeat password</label>
                <input
                  hlmInput
                  id="setup-confirm"
                  type="password"
                  autocomplete="new-password"
                  [attr.aria-invalid]="mismatch() ? 'true' : null"
                  [attr.aria-describedby]="mismatch() ? 'setup-confirm-error' : null"
                  [value]="confirm()"
                  (input)="confirm.set(valueOf($event))"
                />
                @if (mismatch()) {
                  <p id="setup-confirm-error" class="text-destructive text-sm">
                    The passwords do not match.
                  </p>
                }
              </div>
              @if (error(); as message) {
                <p role="alert" class="text-destructive text-sm">{{ message }}</p>
              }
              <button hlmBtn type="submit" class="w-full" [disabled]="!canSubmit()">
                {{ busy() ? 'Saving…' : 'Set password' }}
              </button>
            </form>
          }
        </div>
      </section>
      <p class="text-muted-foreground mt-4 text-center text-xs">
        Already have a password?
        <a routerLink="/sign-in" class="underline underline-offset-4">Sign in</a>
      </p>
    </main>
  `,
})
export class SetupPasswordPage {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly fragment = toSignal(inject(ActivatedRoute).fragment, { initialValue: null });

  protected readonly min = MIN_PASSWORD_LENGTH;
  protected readonly max = MAX_PASSWORD_LENGTH;
  protected readonly token = computed(
    () => new URLSearchParams(this.fragment() ?? '').get('token') ?? '',
  );
  protected readonly password = signal('');
  protected readonly confirm = signal('');
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  protected readonly length = computed(() => [...this.password()].length);
  protected readonly mismatch = computed(
    () => this.confirm() !== '' && this.confirm() !== this.password(),
  );
  protected readonly canSubmit = computed(
    () =>
      !this.busy() &&
      this.length() >= MIN_PASSWORD_LENGTH &&
      this.length() <= MAX_PASSWORD_LENGTH &&
      this.confirm() === this.password(),
  );

  protected valueOf(event: Event): string {
    return event.target instanceof HTMLInputElement ? event.target.value : '';
  }

  protected async submit(): Promise<void> {
    if (!this.canSubmit()) {
      return;
    }
    this.busy.set(true);
    this.error.set(null);
    try {
      await this.auth.completePasswordSetup(this.token(), this.password());
      await this.router.navigate(['/sign-in'], { queryParams: { passwordSet: 1 } });
    } catch (e) {
      const gone = e instanceof AuthError && e.status === 410;
      this.error.set(
        gone
          ? 'This link is invalid, already used or expired. Ask an Admin for a new one.'
          : e instanceof AuthError
            ? e.message
            : 'Something went wrong. Try again.',
      );
    } finally {
      this.busy.set(false);
    }
  }
}
