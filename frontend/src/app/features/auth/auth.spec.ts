import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { firstValueFrom } from 'rxjs';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import { type AuthConfig, authInterceptor, AuthService } from '../../data-access/auth';
import { answerQueryTree, TEST_USER } from '../../testing/auth';
import { safeReturnUrl } from './sign-in-page';

describe('Authentication (frontend)', () => {
  let harness: RouterTestingHarness;
  const el = () => harness.routeNativeElement as HTMLElement;
  const http = () => TestBed.inject(HttpTestingController);
  const url = () => TestBed.inject(Router).url;
  const stable = () => harness.fixture.whenStable();
  const type = async (selector: string, value: string) => {
    const input = el().querySelector<HTMLInputElement>(selector) as HTMLInputElement;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    await stable();
  };
  const submit = async () => {
    el().querySelector<HTMLFormElement>('form')?.dispatchEvent(new Event('submit'));
    await Promise.resolve();
  };

  /** Waits (a few ticks) for a request the app makes on its own, e.g. the guard's /me. */
  async function nextRequest(match: string) {
    for (let i = 0; i < 50; i++) {
      const found = http().match(match);
      if (found.length) {
        return found[0];
      }
      await new Promise((resolve) => setTimeout(resolve));
    }
    throw new Error(`no request to ${match}`);
  }

  let configured = false;
  function configure(): void {
    configured = true;
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        provideHttpClient(withInterceptors([answerQueryTree(), authInterceptor])),
        provideHttpClientTesting(),
      ],
    });
  }

  /** Starts the app at `path` while not signed in: the guard asks /me and gets 401. */
  /**
   * Starts the app at `path` while not signed in; guarded routes (and /sign-in) ask /me and get 401. On the
   * sign-in page, answers its GET /auth-config with `authConfig`.
   */
  async function openAnonymous(
    path: string,
    asksMe = true,
    authConfig: AuthConfig = { passwordSignIn: 'everyone' },
  ): Promise<void> {
    configure();
    const created = RouterTestingHarness.create(path);
    if (asksMe) {
      (await nextRequest('/api/v1/me')).flush(
        { type: 'about:blank', title: 'Unauthorized', status: 401 },
        { status: 401, statusText: 'Unauthorized' },
      );
    }
    harness = await created;
    await stable();
    if (url().startsWith('/sign-in')) {
      (await nextRequest('/api/v1/auth-config')).flush(authConfig);
      await new Promise((resolve) => setTimeout(resolve));
      await stable();
    }
  }

  afterEach(() => {
    if (configured) {
      // A sign-in page reached later in a test asks for the sign-in options too.
      http()
        .match('/api/v1/auth-config')
        .forEach((r) => r.flush({ passwordSignIn: 'everyone' }));
      http().verify();
    }
    configured = false;
  });

  it('sends anonymous users to sign-in and back to the page they wanted', async () => {
    await openAnonymous('/queries?connector=shodan');
    expect(url()).toBe('/sign-in?returnUrl=%2Fqueries%3Fconnector%3Dshodan');
    expect(el().querySelector('h1')?.textContent).toContain('Sign in');

    await type('#sign-in-email', ' jdoe@example.com ');
    await type('#sign-in-password', 'correct horse battery staple');
    await submit();
    const request = await nextRequest('/api/v1/sessions');
    expect(request.request.method).toBe('POST');
    expect(request.request.body).toEqual({
      email: 'jdoe@example.com',
      password: 'correct horse battery staple',
    });
    request.flush(TEST_USER);
    await stable();
    await stable();
    expect(url()).toBe('/queries?connector=shodan');
    expect(TestBed.inject(AuthService).user()?.displayName).toBe('Jane Doe');
  });

  it('shows the server message for wrong credentials and for too many attempts', async () => {
    await openAnonymous('/sign-in');
    await type('#sign-in-email', 'jdoe@example.com');
    await type('#sign-in-password', 'wrong');
    await submit();
    http().expectOne('/api/v1/sessions').flush(
      {
        type: 'about:blank',
        title: 'Unauthorized',
        status: 401,
        detail: 'invalid email or password',
      },
      { status: 401, statusText: 'Unauthorized' },
    );
    await stable();
    expect(el().querySelector('[role="alert"]')?.textContent).toContain(
      'invalid email or password',
    );
    expect(el().querySelector<HTMLInputElement>('#sign-in-password')?.value).toBe('');

    await type('#sign-in-password', 'wrong again');
    await submit();
    http()
      .expectOne('/api/v1/sessions')
      .flush(
        {
          type: 'about:blank',
          title: 'Too Many Requests',
          status: 429,
          detail: 'too many failed sign-in attempts; try again in 14m59s',
        },
        { status: 429, statusText: 'Too Many Requests', headers: { 'Retry-After': '899' } },
      );
    await stable();
    expect(el().querySelector('[role="alert"]')?.textContent).toContain('try again in 14m59s');
    expect(url()).toBe('/sign-in');
  });

  it('offers single sign-on next to the password form, back to the page the user wanted', async () => {
    await openAnonymous('/queries?connector=shodan', true, {
      passwordSignIn: 'everyone',
      sso: { name: 'Okta' },
    });
    const sso = el().querySelector<HTMLAnchorElement>('a[href*="/sessions/oidc"]');
    expect(sso?.textContent).toContain('Sign in with Okta');
    expect(sso?.getAttribute('href')).toBe(
      '/api/v1/sessions/oidc?returnUrl=%2Fqueries%3Fconnector%3Dshodan',
    );
    expect(el().querySelector('#sign-in-email')).not.toBeNull();
    expect(el().textContent).toContain("Use your organization's account.");
  });

  it('folds the password form away when only Admins may use a password', async () => {
    await openAnonymous('/sign-in', true, { passwordSignIn: 'admins', sso: { name: 'Okta' } });
    const trigger = [...el().querySelectorAll('button')].find((b) =>
      b.textContent?.includes('Admin sign-in with password'),
    );
    expect(trigger?.getAttribute('aria-expanded')).toBe('false');
    trigger?.click();
    await stable();
    expect(trigger?.getAttribute('aria-expanded')).toBe('true');

    await type('#sign-in-email', 'dan@example.org');
    await type('#sign-in-password', 'correct horse battery staple');
    await submit();
    http().expectOne('/api/v1/sessions').flush(
      {
        type: 'about:blank',
        title: 'Forbidden',
        status: 403,
        detail: 'Sign in with single sign-on. Only Admins may use a password.',
      },
      { status: 403, statusText: 'Forbidden' },
    );
    await stable();
    expect(el().querySelector('[role="alert"]')?.textContent).toContain(
      'Only Admins may use a password.',
    );
  });

  it('explains why single sign-on did not work', async () => {
    await openAnonymous('/sign-in?ssoError=deactivated', true, {
      passwordSignIn: 'everyone',
      sso: { name: 'Okta' },
    });
    expect(el().querySelector('[role="alert"]')?.textContent).toContain(
      'Your account is deactivated.',
    );
  });

  it("names the instance's own app, without the logo, when it has one", async () => {
    await openAnonymous('/sign-in?ssoError=other-identity', true, {
      passwordSignIn: 'everyone',
      sso: { name: 'Okta' },
      appName: 'Acme Exposure Watch',
    });
    const card = el().querySelector('section[hlmCard]');
    expect(card?.querySelector('img')).toBeNull();
    expect(card?.textContent).toContain('Acme Exposure Watch');
    expect(card?.textContent).not.toContain('IntelCron');
    expect(el().querySelector('[role="alert"]')?.textContent).toContain(
      'Your Acme Exposure Watch account is already linked',
    );
  });

  it('only returns to paths inside the app', () => {
    expect(safeReturnUrl('/observables?fp=only')).toBe('/observables?fp=only');
    for (const bad of [
      undefined,
      '',
      'https://evil.example',
      '//evil.example',
      '/\\evil.example',
    ]) {
      expect(safeReturnUrl(bad)).toBe('/');
    }
  });

  it('sets a password with the token from the link fragment, then asks to sign in', async () => {
    await openAnonymous('/setup-password#token=abc123', false);
    const button = () =>
      el().querySelector<HTMLButtonElement>('button[type="submit"]') as HTMLButtonElement;

    await type('#setup-password', 'too short');
    expect(button().disabled).toBe(true);
    expect(el().querySelector('#setup-password-hint')?.textContent).toContain('9 / 15');

    await type('#setup-password', 'correct horse battery staple');
    await type('#setup-confirm', 'correct horse battery stapler');
    expect(el().textContent).toContain('do not match');
    expect(button().disabled).toBe(true);

    await type('#setup-confirm', 'correct horse battery staple');
    expect(button().disabled).toBe(false);
    await submit();
    const request = await nextRequest('/api/v1/password-setup');
    expect(request.request.body).toEqual({
      token: 'abc123',
      password: 'correct horse battery staple',
    });
    request.flush(null, { status: 204, statusText: 'No Content' });
    // Going to /sign-in: its guard checks /me (still not signed in).
    (await nextRequest('/api/v1/me')).flush(
      { status: 401 },
      { status: 401, statusText: 'Unauthorized' },
    );
    await stable();
    expect(url()).toBe('/sign-in?passwordSet=1');
    expect(el().querySelector('[role="status"]')?.textContent).toContain('Your password is set');
  });

  it('explains an invalid or used setup link, and a link without a token', async () => {
    await openAnonymous('/setup-password#token=used', false);
    await type('#setup-password', 'correct horse battery staple');
    await type('#setup-confirm', 'correct horse battery staple');
    await submit();
    (await nextRequest('/api/v1/password-setup')).flush(
      { type: 'about:blank', title: 'Gone', status: 410 },
      { status: 410, statusText: 'Gone' },
    );
    await stable();
    expect(el().querySelector('[role="alert"]')?.textContent).toContain(
      'Ask an Admin for a new one',
    );

    await harness.navigateByUrl('/setup-password');
    await stable();
    expect(el().querySelector('[role="alert"]')?.textContent).toContain('This link is incomplete');
  });

  it('a 401 from any other API call ends the session and goes to sign-in', async () => {
    configure();
    const auth = TestBed.inject(AuthService);
    auth.setUser(TEST_USER);
    harness = await RouterTestingHarness.create('/observables');
    await stable();

    const call = firstValueFrom(TestBed.inject(HttpClient).get('/api/v1/connectors')).catch(
      () => 'failed',
    );
    http()
      .expectOne('/api/v1/connectors')
      .flush({ status: 401 }, { status: 401, statusText: 'Unauthorized' });
    expect(await call).toBe('failed');
    await stable();
    expect(auth.user()).toBeNull();
    expect(url()).toBe('/sign-in?returnUrl=%2Fobservables');
  });
});
