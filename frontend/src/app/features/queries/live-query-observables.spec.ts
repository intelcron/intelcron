import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { QueryObservableList } from '../../data-access/query-observables-api';
import { provideSignedIn } from '../../testing/auth';
import { S7_QUERY } from '../../testing/queries';

const LIST: QueryObservableList = {
  items: [
    {
      type: 'ip',
      value: '198.51.100.7',
      firstSeen: '2026-11-25T06:00:00Z',
      lastSeen: '2026-11-27T06:00:00Z',
      timesSeen: 2,
      matchesAsset: false,
    },
  ],
  page: 1,
  pageSize: 25,
  total: 1,
  falsePositives: 0,
  assetMatches: 0,
  facets: { types: [{ value: 'ip', label: 'IP', count: 1 }], lastSeen: [] },
};

describe('Observables tab of a real Query', () => {
  let harness: RouterTestingHarness;
  const http = () => TestBed.inject(HttpTestingController);
  const root = () => harness.routeNativeElement as HTMLElement;
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  const settle = async () => {
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
  };
  async function next(part: string) {
    for (let i = 0; i < 50; i++) {
      const found = http().match((r) => r.urlWithParams.includes(part));
      if (found.length) {
        return found[0];
      }
      await tick();
    }
    throw new Error(`no request to ${part}`);
  }

  beforeEach(async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(undefined, { observables: 'backend' }),
      ],
    });
    harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}/observables`);
    (await next(`/api/v1/queries/${S7_QUERY.id}`)).flush(S7_QUERY);
    (await next(`/api/v1/queries/${S7_QUERY.id}/observables`)).flush(LIST);
    await settle();
  });

  it('opens the Observable side panel on a row click, loaded by type and value', async () => {
    root().querySelector<HTMLElement>('tbody tr td:last-child')?.click();
    const req = await next('/api/v1/observable-sightings');
    expect(req.request.urlWithParams).toBe(
      '/api/v1/observable-sightings?type=ip&value=198.51.100.7',
    );
    req.flush({
      type: 'ip',
      value: '198.51.100.7',
      firstSeen: '2026-11-20T06:00:00Z',
      lastSeen: '2026-11-27T06:00:00Z',
      queries: [
        {
          id: S7_QUERY.id,
          name: S7_QUERY.name,
          connector: 'shodan',
          firstSeen: '2026-11-25T06:00:00Z',
          lastSeen: '2026-11-27T06:00:00Z',
          timesSeen: 2,
          matchesAsset: false,
          deleted: false,
        },
      ],
    });
    await settle();
    const sheet =
      document.querySelector('hlm-sheet-content')?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(sheet).toContain('198.51.100.7');
    expect(sheet).toContain('Found by 1 Query');
    expect(sheet).toContain(S7_QUERY.name);
    expect(root().querySelector('tbody tr')?.classList).toContain('bg-muted');
  });

  it('opens the panel from the Observable button (keyboard), not from the checkbox', async () => {
    (root().querySelector('tbody [role="checkbox"]') as HTMLElement).click();
    await settle();
    expect(http().match((r) => r.url.includes('/observable-sightings'))).toHaveLength(0);
    root()
      .querySelector<HTMLButtonElement>('button[aria-label="Show details of 198.51.100.7"]')
      ?.click();
    expect((await next('/api/v1/observable-sightings')).request.params.get('value')).toBe(
      '198.51.100.7',
    );
  });
});
