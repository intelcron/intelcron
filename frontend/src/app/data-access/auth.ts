import { HttpClient, HttpErrorResponse, type HttpInterceptorFn } from '@angular/common/http';
import { computed, inject, Injectable, signal } from '@angular/core';
import { type CanActivateFn, Router } from '@angular/router';
import { catchError, firstValueFrom, map, of, tap, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { completePasswordSetup } from '../api/generated/fn/identity/complete-password-setup';
import { createSession } from '../api/generated/fn/identity/create-session';
import { deleteCurrentSession } from '../api/generated/fn/identity/delete-current-session';
import { getAuthConfig } from '../api/generated/fn/identity/get-auth-config';
import { getMe } from '../api/generated/fn/identity/get-me';
import { startSsoSignIn } from '../api/generated/fn/identity/start-sso-sign-in';
import type { AuthConfig } from '../api/generated/models/auth-config';
import type { Me } from '../api/generated/models/me';
import type { Problem } from '../api/generated/models/problem';

export type { AuthConfig, Me };

/** The app's name when the instance has none of its own (INTELCRON_APP_NAME). */
export const DEFAULT_APP_NAME = 'IntelCron';

/** Used when the sign-in options cannot be loaded: password sign-in for everyone, no SSO. */
export const DEFAULT_AUTH_CONFIG: AuthConfig = { passwordSignIn: 'everyone' };

/** A failed sign-in or password setup, with the message to show. */
export class AuthError extends Error {
  constructor(
    message: string,
    readonly status: number,
    /** Seconds until a new sign-in is allowed (429). */
    readonly retryAfter?: number,
  ) {
    super(message);
  }
}

/**
 * The signed-in user and the identity API (ADR-0010): sign in and out, password setup. Sessions live in an
 * HttpOnly cookie, so the browser keeps them; this service only knows who is signed in.
 */
@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly http = inject(HttpClient);
  private readonly apiConfig = inject(ApiConfiguration);

  private readonly current = signal<Me | null>(null);
  private loaded: Promise<Me | null> | null = null;
  private config: Promise<AuthConfig> | null = null;
  private readonly ownName = signal<string | null>(null);

  /**
   * The instance's own name (INTELCRON_APP_NAME, from GET /auth-config), or null: IntelCron with its logo.
   * Shown instead of "IntelCron", without the logo.
   */
  readonly customAppName = this.ownName.asReadonly();
  /** The name to show: the instance's own, else IntelCron. */
  readonly appName = computed(() => this.ownName() ?? DEFAULT_APP_NAME);

  /** The signed-in user, or null. */
  readonly user = this.current.asReadonly();
  readonly signedIn = computed(() => this.current() !== null);
  /** Analysts and Admins create Queries and Unified views; Viewers only read (docs/permissions.md). */
  readonly canCreate = computed(() => !!this.current() && this.current()?.role !== 'viewer');

  /** Loads the signed-in user once (GET /me); null when not signed in or the server is unreachable. */
  ensureLoaded(): Promise<Me | null> {
    this.loaded ??= firstValueFrom(
      getMe(this.http, this.apiConfig.rootUrl).pipe(
        map((r) => r.body),
        catchError(() => of(null)),
      ),
    ).then((me) => {
      this.current.set(me);
      return me;
    });
    return this.loaded;
  }

  /**
   * How users sign in here and the instance's name (GET /auth-config), loaded once (at app start, see
   * app.config.ts); DEFAULT_AUTH_CONFIG when it cannot be loaded.
   */
  authConfig(): Promise<AuthConfig> {
    this.config ??= firstValueFrom(
      getAuthConfig(this.http, this.apiConfig.rootUrl).pipe(
        map((r) => r.body),
        catchError(() => of(DEFAULT_AUTH_CONFIG)),
      ),
    ).then((config) => {
      this.ownName.set(config.appName?.trim() || null);
      return config;
    });
    return this.config;
  }

  /**
   * Where the browser goes to sign in with SSO (a full page navigation, not an API call); afterwards the
   * server sends it back to `returnUrl` (only paths inside the app).
   */
  ssoUrl(returnUrl: string): string {
    return `${this.apiConfig.rootUrl}${startSsoSignIn.PATH}?returnUrl=${encodeURIComponent(returnUrl)}`;
  }

  /** Signs in; rejects with AuthError (401 wrong credentials, 403 SSO required, 429 too many attempts). */
  async signIn(email: string, password: string): Promise<Me> {
    const me = await firstValueFrom(
      createSession(this.http, this.apiConfig.rootUrl, { body: { email, password } }).pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toAuthError(e))),
      ),
    );
    this.setUser(me);
    return me;
  }

  /** Signs out; the local state is cleared even when the request fails. */
  async signOut(): Promise<void> {
    try {
      await firstValueFrom(deleteCurrentSession(this.http, this.apiConfig.rootUrl));
    } catch {
      // The session may already be gone; nothing else to do.
    } finally {
      this.setUser(null);
    }
  }

  /** Sets a password with a one-time setup token; rejects with AuthError (400 rule, 410 link invalid). */
  async completePasswordSetup(token: string, password: string): Promise<void> {
    await firstValueFrom(
      completePasswordSetup(this.http, this.apiConfig.rootUrl, { body: { token, password } }).pipe(
        catchError((e: unknown) => throwError(() => toAuthError(e))),
      ),
    );
  }

  /** Called when the API answers 401: the session ended (expired, signed out elsewhere). */
  sessionEnded(): void {
    this.setUser(null);
  }

  /** For tests and after sign-in: the known current user. */
  setUser(me: Me | null): void {
    this.current.set(me);
    this.loaded = Promise.resolve(me);
  }
}

function toAuthError(e: unknown): AuthError {
  if (e instanceof HttpErrorResponse) {
    const problem = e.error as Partial<Problem> | null;
    const retry = Number(e.headers?.get('Retry-After'));
    if (e.status === 0) {
      return new AuthError('Cannot reach the server. Try again in a moment.', 0);
    }
    return new AuthError(
      problem?.detail ?? problem?.title ?? 'Something went wrong. Try again.',
      e.status,
      retry || undefined,
    );
  }
  return new AuthError('Something went wrong. Try again.', 0);
}

/** Routes that need a signed-in user: otherwise go to /sign-in, then come back. */
export const authGuard: CanActivateFn = async (_route, state) => {
  const router = inject(Router);
  const me = await inject(AuthService).ensureLoaded();
  return me
    ? true
    : router.createUrlTree(['/sign-in'], {
        queryParams: state.url !== '/' ? { returnUrl: state.url } : {},
      });
};

/** Admin-only pages (e.g. Settings → Users): other roles go to Home. Runs after authGuard. */
export const adminGuard: CanActivateFn = async () => {
  const router = inject(Router);
  const me = await inject(AuthService).ensureLoaded();
  return me?.role === 'admin' ? true : router.createUrlTree(['/']);
};

/** Pages Viewers do not use (Connectors, New Query, New Unified view): Viewers go to Home. Runs after authGuard. */
export const notViewerGuard: CanActivateFn = async () => {
  const router = inject(Router);
  const me = await inject(AuthService).ensureLoaded();
  return me && me.role !== 'viewer' ? true : router.createUrlTree(['/']);
};

/** Sign-in and setup pages: a signed-in user goes to Home instead. */
export const guestGuard: CanActivateFn = async () => {
  const router = inject(Router);
  const me = await inject(AuthService).ensureLoaded();
  return me ? router.createUrlTree(['/']) : true;
};

/**
 * Any 401 from the API (other than signing in or loading /me) means the session ended: clear the user and
 * go to /sign-in, returning to the current page afterwards.
 */
export const authInterceptor: HttpInterceptorFn = (req, next) => {
  const auth = inject(AuthService);
  const router = inject(Router);
  return next(req).pipe(
    tap({
      error: (e: unknown) => {
        const ownCall =
          req.url.endsWith('/sessions') ||
          req.url.endsWith('/me') ||
          req.url.endsWith('/password-setup');
        if (e instanceof HttpErrorResponse && e.status === 401 && !ownCall && auth.signedIn()) {
          auth.sessionEnded();
          void router.navigate(['/sign-in'], { queryParams: { returnUrl: router.url } });
        }
      },
    }),
  );
};
