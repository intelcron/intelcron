import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../app.router';
import { routes } from '../app.routes';
import { provideSignedIn, TEST_USER } from '../testing/auth';
import { HttpTestingController } from '@angular/common/http/testing';
import { AuthService } from '../data-access/auth';

describe('Shell', () => {
  let harness: RouterTestingHarness;
  let el: HTMLElement;

  beforeEach(async () => {
    localStorage.setItem('ic-theme', 'light');
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn()],
    });
    harness = await RouterTestingHarness.create('/queries');
    el = harness.routeNativeElement as HTMLElement;
  });

  it('shows the logo and the glossary-named navigation entries', () => {
    expect(el.querySelector('hlm-sidebar-header')?.textContent).toContain('IntelCron');
    const links = [...el.querySelectorAll<HTMLAnchorElement>('nav a[hlmSidebarMenuButton]')];
    expect(links.map((a) => a.textContent?.trim())).toEqual([
      'Home',
      'Queries',
      'Unified views',
      'Observables',
      'Assets',
      'Connectors',
    ]);
    expect(links.map((a) => a.getAttribute('href'))).toEqual([
      '/',
      '/queries',
      '/unified-views',
      '/observables',
      '/assets',
      '/connectors',
    ]);
    links.forEach((a) => expect(a.querySelector('ng-icon')).not.toBeNull());
  });

  it("shows the instance's own name instead of IntelCron and its logo", async () => {
    expect(el.querySelector('hlm-sidebar-header img[src="logo.png"]')).not.toBeNull();
    const config = TestBed.inject(AuthService).authConfig();
    TestBed.inject(HttpTestingController)
      .expectOne('/api/v1/auth-config')
      .flush({ passwordSignIn: 'everyone', appName: 'Acme Exposure Watch' });
    await config;
    await harness.fixture.whenStable();
    const header = el.querySelector('hlm-sidebar-header');
    expect(header?.textContent).toContain('Acme Exposure Watch');
    expect(header?.textContent).not.toContain('IntelCron');
    expect(header?.querySelector('img')).toBeNull();
    expect(header?.querySelector('a')?.getAttribute('aria-label')).toBe('Acme Exposure Watch home');
  });

  it('marks the active entry and updates the page title on navigation', async () => {
    const active = () => el.querySelector('nav a[aria-current="page"]')?.textContent?.trim();
    await harness.fixture.whenStable();
    expect(active()).toBe('Queries');

    await harness.navigateByUrl('/observables');
    await harness.fixture.whenStable();
    expect(TestBed.inject(Router).url).toBe('/observables');
    expect(active()).toBe('Observables');
    expect(el.querySelector('header h1')?.textContent).toContain('Observables');
  });

  it('collapses the sidebar with the trigger', async () => {
    const sidebar = el.querySelector('hlm-sidebar');
    expect(sidebar?.getAttribute('data-state')).toBe('expanded');

    el.querySelector<HTMLButtonElement>('button[hlmSidebarTrigger]')?.click();
    harness.detectChanges();
    await harness.fixture.whenStable();
    expect(sidebar?.getAttribute('data-state')).toBe('collapsed');
    expect(sidebar?.getAttribute('data-collapsible')).toBe('icon');
  });

  it('opens the user menu from the username button', async () => {
    const trigger = el.querySelector<HTMLButtonElement>('button[aria-label^="User menu"]');
    expect(trigger?.textContent?.replace(/\s+/g, ' ')).toContain('Jane Doe (admin)');
    expect(trigger?.querySelector('[hlmAvatarFallback]')?.textContent?.trim()).toBe('JD');

    trigger?.click();
    harness.detectChanges();
    await harness.fixture.whenStable();
    const items = [...document.querySelectorAll('[hlmDropdownMenuItem]')].map((i) =>
      i.textContent?.trim(),
    );
    expect(items).toEqual(['Settings', 'Dark mode', 'Sign out']);
  });

  it('signs out from the user menu and goes to the sign-in page', async () => {
    el.querySelector<HTMLButtonElement>('button[aria-label^="User menu"]')?.click();
    harness.detectChanges();
    await harness.fixture.whenStable();
    const signOut = [...document.querySelectorAll<HTMLButtonElement>('[hlmDropdownMenuItem]')].find(
      (i) => i.textContent?.includes('Sign out'),
    );
    signOut?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    const request = TestBed.inject(HttpTestingController).expectOne('/api/v1/sessions/current');
    expect(request.request.method).toBe('DELETE');
    request.flush(null, { status: 204, statusText: 'No Content' });
    await harness.fixture.whenStable();
    expect(TestBed.inject(Router).url).toBe('/sign-in');
    expect(TestBed.inject(AuthService).user()).toBeNull();
  });

  it('has a subtle Create Query shortcut next to the logo', () => {
    const link = el.querySelector<HTMLAnchorElement>(
      'hlm-sidebar-header a[aria-label="Create Query"]',
    );
    expect(link?.getAttribute('href')).toBe('/queries/new');
    expect(link?.className).not.toContain('bg-primary');
  });
});

describe('Shell for a Viewer', () => {
  it('hides Connectors from the menu, sends /connectors Home and shows the role', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role: 'viewer' }),
      ],
    });
    const harness = await RouterTestingHarness.create('/connectors');
    const el = harness.routeNativeElement as HTMLElement;
    expect(TestBed.inject(Router).url).toBe('/');
    const links = [...el.querySelectorAll('nav a[hlmSidebarMenuButton]')];
    expect(links.map((a) => a.textContent?.trim())).not.toContain('Connectors');
    const trigger = el.querySelector('button[aria-label^="User menu"]');
    expect(trigger?.textContent?.replace(/\s+/g, ' ')).toContain('Jane Doe (viewer)');
  });

  it('offers no way to create a Query or Unified view, and sends the create pages Home', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role: 'viewer' }),
      ],
    });
    const router = () => TestBed.inject(Router);
    const harness = await RouterTestingHarness.create('/queries/new');
    expect(router().url).toBe('/');
    await harness.navigateByUrl('/unified-views/new');
    expect(router().url).toBe('/');
    const el = harness.routeNativeElement as HTMLElement;
    const createLinks = () =>
      [...el.querySelectorAll('a')].filter((a) =>
        /\/(queries|unified-views)\/new/.test(a.getAttribute('href') ?? ''),
      );
    expect(el.querySelector('[aria-label="Create Query"]')).toBeNull();
    expect(createLinks()).toEqual([]);
    for (const url of ['/queries', '/unified-views']) {
      await harness.navigateByUrl(url);
      harness.detectChanges();
      expect(el.querySelector('[hlmCardHeader]')).not.toBeNull();
      expect(createLinks()).toEqual([]);
    }
  });
});
