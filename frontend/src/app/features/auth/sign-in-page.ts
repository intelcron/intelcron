import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DOCUMENT,
  inject,
  input,
  signal,
} from '@angular/core';
import { Router } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideChevronDown, lucideLogIn } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmCollapsibleImports } from '@spartan-ng/helm/collapsible';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { AuthError, type AuthConfig, AuthService } from '../../data-access/auth';

/** Only same-app paths are allowed after sign-in (no open redirects to other sites). */
export function safeReturnUrl(url: string | undefined): string {
  return url && url.startsWith('/') && !url.startsWith('//') && !url.startsWith('/\\') ? url : '/';
}

/** What the `ssoError` codes from the SSO callback mean (ADR-0010), naming the app (appName). */
export function ssoErrors(appName: string): Record<string, string> {
  return {
    failed: 'Single sign-on did not work. Try again, or ask an Admin if it keeps failing.',
    cancelled: 'Single sign-on was cancelled.',
    'no-email': `Your identity provider did not share your email address, which ${appName} needs. Ask an Admin.`,
    'email-unverified': `Your identity provider has not verified your email address, which ${appName} needs to sign you in. Ask an Admin.`,
    'other-identity': `Your ${appName} account is already linked to another single sign-on identity. Ask an Admin.`,
    deactivated: 'Your account is deactivated. Ask an Admin to reactivate it.',
  };
}

/**
 * Sign in (ADR-0010): with single sign-on when the instance has it, and/or with email and password. With
 * password sign-in for Admins only, the password form is folded away under "Admin sign-in". After success,
 * returns to the page the user wanted (`returnUrl`), or Home.
 */
@Component({
  selector: 'app-sign-in-page',
  imports: [
    NgTemplateOutlet,
    NgIcon,
    HlmButtonImports,
    HlmCardImports,
    HlmCollapsibleImports,
    HlmInputImports,
    HlmLabelImports,
  ],
  providers: [provideIcons({ lucideLogIn, lucideChevronDown })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'bg-muted/40 flex min-h-dvh items-center justify-center p-4' },
  template: `
    <main class="w-full max-w-sm">
      <section hlmCard aria-labelledby="sign-in-title">
        <div hlmCardHeader>
          <div class="mb-2 flex items-center gap-2" aria-hidden="true">
            @if (!auth.customAppName()) {
              <img src="logo.png" alt="" class="size-7 rounded-md" width="28" height="28" />
            }
            <span class="font-semibold">{{ auth.appName() }}</span>
          </div>
          <h1 hlmCardTitle id="sign-in-title">Sign in</h1>
          <p hlmCardDescription>
            @if (config()?.sso) {
              Use your organization's account.
            } @else {
              Use the email address and password of your {{ auth.appName() }} account.
            }
          </p>
        </div>
        <div hlmCardContent class="grid gap-4">
          @if (passwordSet()) {
            <p role="status" class="bg-muted rounded-md px-3 py-2 text-sm">
              Your password is set. Sign in with it now.
            </p>
          }
          @if (ssoMessage(); as message) {
            <p role="alert" class="text-destructive text-sm">{{ message }}</p>
          }
          @if (!config()) {
            <p class="text-muted-foreground text-sm" aria-live="polite">Loading…</p>
          } @else {
            @if (config()?.sso; as sso) {
              <a hlmBtn class="w-full" [href]="ssoHref()">
                <ng-icon name="lucideLogIn" aria-hidden="true" />
                Sign in with {{ sso.name }}
              </a>
            }
            @if (adminsOnly()) {
              <div
                hlmCollapsible
                [expanded]="showAdminForm()"
                (expandedChange)="showAdminForm.set($event)"
              >
                <button
                  hlmCollapsibleTrigger
                  hlmBtn
                  variant="ghost"
                  size="sm"
                  type="button"
                  class="text-muted-foreground w-full"
                >
                  Admin sign-in with password
                  <ng-icon
                    name="lucideChevronDown"
                    aria-hidden="true"
                    class="transition-transform"
                    [class.rotate-180]="showAdminForm()"
                  />
                </button>
                <div hlmCollapsibleContent class="pt-3">
                  <ng-container [ngTemplateOutlet]="passwordForm" />
                </div>
              </div>
            } @else {
              @if (config()?.sso) {
                <div
                  class="text-muted-foreground flex items-center gap-3 text-xs"
                  aria-hidden="true"
                >
                  <span class="bg-border h-px flex-1"></span>or<span
                    class="bg-border h-px flex-1"
                  ></span>
                </div>
              }
              <ng-container [ngTemplateOutlet]="passwordForm" />
            }
          }
        </div>
      </section>
      <p class="text-muted-foreground mt-4 text-center text-xs">
        Forgot your password? Ask an Admin of your Organization.
      </p>
    </main>

    <ng-template #passwordForm>
      <form class="grid gap-4" (submit)="$event.preventDefault(); submit()">
        <div class="grid gap-2">
          <label hlmLabel for="sign-in-email">Email</label>
          <input
            hlmInput
            id="sign-in-email"
            type="email"
            autocomplete="username"
            required
            [value]="email()"
            (input)="email.set(valueOf($event))"
          />
        </div>
        <div class="grid gap-2">
          <label hlmLabel for="sign-in-password">Password</label>
          <input
            hlmInput
            id="sign-in-password"
            type="password"
            autocomplete="current-password"
            required
            [value]="password()"
            (input)="password.set(valueOf($event))"
          />
        </div>
        @if (error(); as message) {
          <p role="alert" class="text-destructive text-sm">{{ message }}</p>
        }
        <button
          hlmBtn
          type="submit"
          class="w-full"
          [variant]="config()?.sso ? 'outline' : 'default'"
          [disabled]="!canSubmit()"
        >
          {{ busy() ? 'Signing in…' : 'Sign in with password' }}
        </button>
      </form>
    </ng-template>
  `,
})
export class SignInPage {
  protected readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);

  /** Query params (withComponentInputBinding). */
  readonly returnUrl = input<string>();
  readonly passwordSet = input(false, { transform: (v: unknown) => v === '1' || v === true });
  /** Set by the SSO callback when single sign-on did not work. */
  readonly ssoError = input<string>();

  protected readonly config = signal<AuthConfig | null>(null);
  protected readonly adminsOnly = computed(() => this.config()?.passwordSignIn === 'admins');
  /** Admin sign-in starts open when the user just set a password or a sign-in failed. */
  protected readonly showAdminForm = signal(false);
  protected readonly ssoHref = computed(() => this.auth.ssoUrl(safeReturnUrl(this.returnUrl())));
  protected readonly ssoMessage = computed(() => {
    const code = this.ssoError();
    if (!code) {
      return null;
    }
    const errors = ssoErrors(this.auth.appName());
    return errors[code] ?? errors['failed'];
  });

  protected readonly email = signal('');
  protected readonly password = signal('');
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly canSubmit = computed(
    () => !this.busy() && this.email().trim() !== '' && this.password() !== '',
  );

  constructor() {
    void this.auth.authConfig().then((config) => {
      this.config.set(config);
      if (this.passwordSet()) {
        this.showAdminForm.set(true);
      }
    });
  }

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
      await this.auth.signIn(this.email().trim(), this.password());
      await this.router.navigateByUrl(safeReturnUrl(this.returnUrl()));
    } catch (e) {
      this.error.set(e instanceof AuthError ? e.message : 'Something went wrong. Try again.');
      this.password.set('');
      this.document.getElementById('sign-in-password')?.focus();
    } finally {
      this.busy.set(false);
    }
  }
}
