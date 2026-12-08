import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import {
  addViewMembers,
  getMockUnifiedViewDetail,
  removeViewMember,
  resetMockViewMembers,
} from '../../mock/unified-view';
import { provideSignedIn } from '../../testing/auth';

describe('Unified view membership (mock)', () => {
  beforeEach(() => resetMockViewMembers());
  afterEach(() => resetMockViewMembers());

  it('adds and removes members, but never below two', () => {
    addViewMembers('v-danfoss-nl', ['q-s7-shodan', 'q-danfoss-shodan']);
    expect(getMockUnifiedViewDetail('v-danfoss-nl')?.view.queryIds).toEqual([
      'q-danfoss-shodan',
      'q-danfoss-censys',
      'q-s7-shodan',
    ]);

    removeViewMember('v-danfoss-nl', 'q-s7-shodan');
    removeViewMember('v-danfoss-nl', 'q-danfoss-censys');
    expect(getMockUnifiedViewDetail('v-danfoss-nl')?.queries.map((q) => q.id)).toEqual([
      'q-danfoss-shodan',
      'q-danfoss-censys',
    ]);
  });
});

describe('Unified view Queries and Alerts tabs', () => {
  let harness: RouterTestingHarness;
  const page = () =>
    (harness.routeNativeElement as HTMLElement).querySelector(
      'app-unified-view-page',
    ) as HTMLElement;
  const rows = () => [
    ...page().querySelectorAll<HTMLTableRowElement>('app-unified-view-queries tbody tr'),
  ];
  const stable = () => harness.fixture.whenStable();

  async function open(url: string): Promise<void> {
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn()],
    });
    harness = await RouterTestingHarness.create(url);
    await stable();
  }

  beforeEach(() => resetMockViewMembers());
  afterEach(() => resetMockViewMembers());

  it('lists members with contribution and removes one after confirmation', async () => {
    await open('/unified-views/v-ot-remote-access/queries');
    const headers = [...page().querySelectorAll('app-unified-view-queries th')].map((th) =>
      th.textContent?.trim(),
    );
    expect(headers).toEqual([
      'Query',
      'Connector',
      'Status',
      'Observables contributed',
      'Only this Query',
      'Last Run',
      'Actions',
    ]);
    expect(rows()).toHaveLength(3);
    expect(rows()[0].textContent).toContain('Paused');

    rows()[0].querySelector<HTMLButtonElement>('button[aria-label^="Remove"]')?.click();
    await stable();
    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    expect(dialog.querySelector('h3')?.textContent).toContain('Remove “NPort admin on port 4800”?');
    [...dialog.querySelectorAll<HTMLButtonElement>('button')]
      .find((b) => b.textContent?.trim() === 'Remove')
      ?.click();
    await stable();

    expect(rows()).toHaveLength(2);
    expect(page().textContent).toContain('2 Queries');
    expect(
      rows().every(
        (r) => r.querySelector<HTMLButtonElement>('button[aria-label^="Remove"]')?.disabled,
      ),
    ).toBe(true);
  });

  it('opens Add Query from the header (?add=1) and adds the picked Query', async () => {
    await open('/unified-views/v-danfoss-nl/overview');
    page().querySelector<HTMLAnchorElement>('header a[href*="add=1"]')?.click();
    await stable();
    expect(TestBed.inject(Router).url).toBe('/unified-views/v-danfoss-nl/queries?add=1');

    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    expect(dialog.querySelector('h3')?.textContent).toContain(
      'Add Queries to Danfoss fridges exposed in NL',
    );
    expect(dialog.textContent).toContain('count as already seen');
    const options = [...dialog.querySelectorAll('ul[aria-label="Queries you can add"] label')];
    expect(options.some((l) => l.textContent?.includes('Danfoss AK-SM web UI'))).toBe(false);
    (options.find((l) => l.textContent?.includes('S7comm on port 102')) as HTMLElement).click();
    await stable();
    [...dialog.querySelectorAll<HTMLButtonElement>('button')]
      .find((b) => b.textContent?.trim() === 'Add 1 Query')
      ?.click();
    await stable();

    expect(TestBed.inject(Router).url).toBe('/unified-views/v-danfoss-nl/queries');
    expect(rows().map((r) => r.querySelector('td a')?.textContent?.trim())).toContain(
      'S7comm on port 102 (NL)',
    );
  });

  it('Alerts tab shows only New hit and Asset hit, explains Volume change, and lists fired Alerts', async () => {
    await open('/unified-views/v-danfoss-nl/alerts');
    const alerts = page().querySelector('app-unified-view-alerts') as HTMLElement;
    const titles = [...alerts.querySelectorAll('[hlmCardTitle]')].map((t) => t.textContent?.trim());
    expect(titles).toEqual([
      'New hit detected',
      'Hit on my assets',
      'Alerts triggered by this Unified view',
    ]);
    expect(alerts.textContent).toContain('Volume change and Anomaly are only available on a Query');
    expect(alerts.querySelectorAll('hlm-switch')).toHaveLength(2);
    expect(alerts.querySelectorAll('tbody tr')).toHaveLength(2);
  });
});
