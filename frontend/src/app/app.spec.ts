import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from './app.router';
import { routes } from './app.routes';
import { provideSignedIn } from './testing/auth';

describe('App routes', () => {
  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn()],
    });
  });

  it('opens Home at the root inside the shell', async () => {
    const harness = await RouterTestingHarness.create('/');
    expect(TestBed.inject(Router).url).toBe('/');
    const el = harness.routeNativeElement as HTMLElement;
    expect(el.querySelector('header h1')?.textContent).toContain('Home');
    expect(el.querySelector('app-home-page')).not.toBeNull();
  });

  it('keeps the showcase outside the shell', async () => {
    const harness = await RouterTestingHarness.create('/showcase');
    const el = harness.routeNativeElement as HTMLElement;
    expect(el.querySelector('hlm-sidebar')).toBeNull();
    expect(el.querySelector('h1')?.textContent).toContain('IntelCron UI showcase');
  });
});
