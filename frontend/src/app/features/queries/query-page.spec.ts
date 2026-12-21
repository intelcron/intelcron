import { toast, toastState } from '@spartan-ng/brain/sonner';
import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { S7_QUERY } from '../../testing/queries';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import { queryAlertRules, resetMockQueryAlertRules } from '../../mock/query-alert-rules';
import { provideSignedIn, TEST_USER } from '../../testing/auth';
import type { Run } from '../../data-access/queries-api';
import type { QueryObservableList } from '../../data-access/query-observables-api';
import { localUtcTime } from './local-utc-time';

describe('Query detail page', () => {
  afterEach(() => resetMockQueryAlertRules());
  let harness: RouterTestingHarness;
  const page = () =>
    (harness.routeNativeElement as HTMLElement).querySelector('app-query-page') as HTMLElement;
  const text = (selector: string) =>
    page().querySelector(selector)?.textContent?.replace(/\s+/g, ' ').trim();

  async function open(url: string): Promise<void> {
    harness = await RouterTestingHarness.create(url);
    await harness.fixture.whenStable();
  }

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn()],
    });
  });

  it('shows name, status, Connector and Schedule labels, query string and breadcrumb', async () => {
    await open('/queries/q-danfoss-shodan');
    expect(TestBed.inject(Router).url).toBe('/queries/q-danfoss-shodan/overview');
    expect(text('h2')).toBe('Danfoss AK-SM web UI');
    const labels = text('ul[aria-label="Query properties"]');
    expect(labels).toContain('Active');
    expect(labels).toContain('Connector:Shodan');
    expect(labels).toContain('Schedule:Every 12 hours');
    expect(text('code')).toBe('http.title:"Danfoss" "AK-SM" country:NL');
    // Short: shown in full, without the expand chevron.
    expect(page().querySelector('ui-expandable-text button')).toBeNull();
    const crumbs = [...page().querySelectorAll('nav[hlmBreadcrumb] li[hlmBreadcrumbItem]')].map(
      (li) => li.textContent?.trim(),
    );
    expect(crumbs).toEqual([
      'Queries',
      'OT Devices',
      'Danfoss refrigeration',
      'Danfoss AK-SM web UI',
    ]);
    expect(page().querySelector('nav[hlmBreadcrumb] a')?.getAttribute('href')).toBe('/queries');
    // A long name is cut off in the breadcrumb (full name on hover), never in the title.
    const current = page().querySelector('[hlmBreadcrumbPage]');
    expect(current?.classList).toContain('truncate');
    expect(current?.getAttribute('title')).toBe('Danfoss AK-SM web UI');
    expect(page().querySelector('h2')?.classList).not.toContain('truncate');
    expect(page().querySelector('h2')?.classList).toContain('wrap-break-word');
  });

  it('links to the Unified views the Query is part of, and only then', async () => {
    await open('/queries/q-danfoss-shodan');
    const link = page().querySelector<HTMLAnchorElement>(
      'header a[href="/unified-views/v-danfoss-nl"]',
    );
    expect(link?.textContent?.trim()).toBe('Danfoss fridges exposed in NL');
    expect(link?.parentElement?.parentElement?.textContent).toContain('Part of');

    await harness.navigateByUrl('/queries/q-rdp-shodan');
    await harness.fixture.whenStable();
    expect(page().querySelector('header a[href^="/unified-views/"]')).toBeNull();
  });

  it('marks the active tab and navigates between sub-pages', async () => {
    await open('/queries/q-danfoss-shodan/overview');
    const current = () => text('nav[aria-label="Query sections"] a[aria-current="page"]');
    expect(current()).toBe('Overview');
    expect(page().querySelector('app-query-overview')).not.toBeNull();

    for (const [path, tab, selector] of [
      ['observables', 'Observables', 'app-query-observables'],
      ['runs', 'Runs', 'app-query-runs'],
      ['assets', 'Assets', 'app-query-assets'],
      ['alerts', 'Alerts', 'app-query-alerts'],
    ] as const) {
      await harness.navigateByUrl(`/queries/q-danfoss-shodan/${path}`);
      await harness.fixture.whenStable();
      expect(current()).toBe(tab);
      expect(page().querySelector(selector)).not.toBeNull();
    }
  });

  it('Overview shows key numbers, chart card, active alerts and the last 5 Runs', async () => {
    await open('/queries/q-danfoss-shodan/overview');
    const overview = page().querySelector('app-query-overview') as HTMLElement;
    expect(overview.textContent).toContain('Total Observables extracted');
    expect(overview.textContent).toContain('Unique IPs in last Run');
    expect(overview.querySelector('#trend-title')?.textContent).toBe('Results');
    expect(overview.textContent).toContain('Active alerts');
    expect(overview.querySelectorAll('app-runs-table tbody tr')).toHaveLength(5);
  });

  it('Overview chart follows the date range (default: last 7 days)', async () => {
    await open('/queries/q-danfoss-shodan/overview');
    const overview = page().querySelector('app-query-overview') as HTMLElement;
    const totals = () =>
      [...overview.querySelectorAll('dl[aria-label="Totals in selected range"] dd')].map((d) =>
        Number(d.textContent?.replace(/\D/g, '')),
      );
    // Two charts in the Results card: volume, and New Observables on their own scale.
    const charts = [...overview.querySelectorAll('ui-time-series-chart [role="img"]')];
    expect(charts.map((c) => c.getAttribute('aria-label'))).toEqual([
      'Volume per Run',
      'New Observables per Run',
    ]);

    // Danfoss Query runs every 12 hours: ~14 Runs in 7 days, ~60 in 30 days (minus failed ones).
    const labels = [
      ...overview.querySelectorAll('dl[aria-label="Totals in selected range"] dt'),
    ].map((d) => d.textContent?.trim());
    expect(labels).toEqual(['Runs', 'Results', 'New Observables']);
    const [runs7, results7, new7] = totals();
    expect(runs7).toBeGreaterThan(8);
    expect(runs7).toBeLessThanOrEqual(14);
    expect(new7).toBeLessThanOrEqual(results7);

    overview.querySelector<HTMLButtonElement>('button[aria-label="Last 30 days"]')?.click();
    await harness.fixture.whenStable();
    const [runs30] = totals();
    expect(runs30).toBeGreaterThan(runs7 * 3);
    expect(runs30).toBeLessThanOrEqual(60);
  });

  it('Overview marks Events on the chart and lists them with the exposure change', async () => {
    await open('/queries/q-danfoss-shodan/overview');
    const overview = page().querySelector('app-query-overview') as HTMLElement;
    const rows = () => [...overview.querySelectorAll('app-events-list li')] as HTMLElement[];
    expect(rows()).toHaveLength(2);
    expect(rows()[0].textContent).toContain('CVE-2026-XXXXX');
    expect(rows()[0].textContent).toContain('outside the selected range');

    // The NCSC advisory (5 days ago) is in the default 7-day range; mock exposure drops after it.
    const advisory = rows()[1].textContent ?? '';
    expect(advisory).toContain('NCSC advisory');
    expect(advisory).toMatch(/−\d+% Results after/);
    // Both charts mark the Events in range.
    const descriptions = [...overview.querySelectorAll('ui-time-series-chart figcaption')].map(
      (f) => f.textContent ?? '',
    );
    expect(descriptions).toHaveLength(2);
    for (const description of descriptions) {
      expect(description).toContain('Events: NCSC advisory');
      expect(description).not.toContain('CVE-2026');
    }

    rows()[0].querySelector<HTMLButtonElement>('button[aria-label^="Remove event"]')?.click();
    await harness.fixture.whenStable();
    expect(rows()).toHaveLength(1);
  });

  it('mock Runs never have more new Observables than Results', async () => {
    const { getMockQueryDetail } = await import('../../mock/query-detail');
    const { MOCK_QUERY_TREE } = await import('../../mock/query-tree');
    const ids =
      JSON.stringify(MOCK_QUERY_TREE)
        .match(/"id":"q-[^"]+"/g)
        ?.map((m) => m.slice(6, -1)) ?? [];
    expect(ids.length).toBeGreaterThan(10);
    for (const id of ids) {
      for (const run of getMockQueryDetail(id)?.runs ?? []) {
        expect(run.new).toBeLessThanOrEqual(run.results);
      }
    }
  });

  it('Observables tab shows the first page of Observables; Runs tab lists every Run', async () => {
    await open('/queries/q-danfoss-shodan/observables');
    expect(page().querySelectorAll('app-query-observables tbody tr')).toHaveLength(25);
    const headers = [...page().querySelectorAll('app-query-observables th')].map((th) =>
      th.textContent?.trim(),
    );
    expect(headers).toEqual(['', 'Observable', 'Type', 'First seen', 'Last seen', 'Times seen']);

    await harness.navigateByUrl('/queries/q-danfoss-shodan/runs');
    await harness.fixture.whenStable();
    expect(page().querySelectorAll('app-query-runs tbody tr')).toHaveLength(50);
  });

  it('Alerts tab lists the Alert rules of the Query with switches, and the triggered Alerts', async () => {
    await open('/queries/q-danfoss-shodan/alerts');
    const alerts = page().querySelector('app-query-alerts') as HTMLElement;
    expect(alerts.textContent).toContain('apply to this Query only');
    expect(alerts.textContent).toContain('Danfoss fridges exposed in NL');
    const titles = [...alerts.querySelectorAll('[hlmCardTitle]')].map((t) => t.textContent?.trim());
    expect(titles).toEqual(['Alert rules', 'Alerts triggered by this Query']);
    const rules = [...alerts.querySelectorAll('app-alert-rules-card li p:first-child')].map((p) =>
      p.firstChild?.textContent?.trim(),
    );
    expect(rules).toEqual(['New hit', 'Volume change', 'Asset hit']);
    expect(alerts.querySelectorAll('app-alert-rules-card hlm-switch')).toHaveLength(3);
  });

  it('Alerts tab: turning a rule off keeps it, marked Off; removing it takes it out', async () => {
    await open('/queries/q-danfoss-shodan/alerts');
    const card = () => page().querySelector('app-alert-rules-card') as HTMLElement;
    const toggle = card().querySelector(
      'hlm-switch [aria-label^="Volume change"]',
    ) as HTMLButtonElement;
    toggle.click();
    await harness.fixture.whenStable();
    expect(
      queryAlertRules('q-danfoss-shodan').find((r) => r.type === 'volume-change')?.enabled,
    ).toBe(false);
    expect(card().querySelectorAll('li')[1].textContent).toContain('Off');

    card().querySelector<HTMLButtonElement>('button[aria-label^="Remove Asset hit"]')?.click();
    await harness.fixture.whenStable();
    expect(queryAlertRules('q-danfoss-shodan').map((r) => r.type)).toEqual([
      'new-hit',
      'volume-change',
    ]);
  });

  it('pauses and resumes (mock) and disables Run now while paused', async () => {
    await open('/queries/q-danfoss-shodan');
    const button = (label: string) =>
      [...page().querySelectorAll<HTMLButtonElement>('header button')].find((b) =>
        b.textContent?.includes(label),
      );

    button('Pause')?.click();
    await harness.fixture.whenStable();
    expect(text('ul[aria-label="Query properties"]')).toContain('Paused');
    expect(button('Run now')?.disabled).toBe(true);

    button('Resume')?.click();
    await harness.fixture.whenStable();
    expect(text('ul[aria-label="Query properties"]')).toContain('Active');
  });

  /** Opens a real Query and answers GET /queries/{id} (its Runs get the default answer). */
  async function openReal(path: string): Promise<string> {
    harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}${path}`);
    const http = TestBed.inject(HttpTestingController);
    for (let i = 0; i < 50; i++) {
      const found = http.match((r) => r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}`));
      if (found.length) {
        found.forEach((r) => r.flush(S7_QUERY));
        break;
      }
      await new Promise((resolve) => setTimeout(resolve));
    }
    for (let i = 0; i < 5; i++) {
      await new Promise((resolve) => setTimeout(resolve));
      harness.fixture.detectChanges();
    }
    return (harness.routeNativeElement as HTMLElement).textContent?.replace(/\s+/g, ' ') ?? '';
  }

  it('shows a real Query with all tabs and the Overview cards, each with an empty state', async () => {
    const page = await openReal('');
    expect(text('h2')).toBe(S7_QUERY.name);
    expect(page).toContain('Every 6 hours');
    const tabs = [
      ...(harness.routeNativeElement as HTMLElement).querySelectorAll(
        'nav[aria-label="Query sections"] a',
      ),
    ];
    expect(tabs.map((a) => a.textContent?.trim())).toEqual([
      'Overview',
      'Observables',
      'Runs',
      'Assets',
      'Alerts',
    ]);
    expect(tabs[0].getAttribute('aria-current')).toBe('page');
    const titles = [...(harness.routeNativeElement as HTMLElement).querySelectorAll('h3, h4')].map(
      (h) => h.textContent?.trim(),
    );
    expect(titles).toEqual([
      'Results',
      'No Results yet',
      'Events',
      'Info',
      'Active alerts',
      'No open Alerts',
      'Recent runs',
      'No Runs yet',
    ]);
    expect(page).toContain(`The next Run is queued ${localUtcTime('2026-11-27T12:00:00Z')}.`);
    const info = [
      ...(harness.routeNativeElement as HTMLElement).querySelectorAll(
        'section[aria-labelledby="info-title"] dt, section[aria-labelledby="info-title"] dd',
      ),
    ].map((el) => el.textContent?.replace(/\s+/g, ' ').trim());
    expect(info).toEqual([
      'Author',
      'Ana Analyst',
      'Description',
      'Siemens S7 PLCs reachable from the internet. See the NCSC advisory.',
      'Created',
      'Nov 27, 2026',
      'Next Run',
      localUtcTime('2026-11-27T12:00:00Z'),
      'Schedule',
      'Every 6 hours',
      'Max results',
      '100 per Run',
      'Tracked Observables',
      'IP, Port/service',
      'Confidence',
      'Medium',
      'TLP marking',
      'TLP:AMBER',
    ]);
    // The header keeps status and Connector; the rest moved to the Info card.
    const labels = text('ul[aria-label="Query properties"]');
    expect(labels).toContain('Active');
    expect(labels).not.toContain('Every 6 hours');
    expect(page).not.toContain('Created by');
    expect(page).toContain('Observables matching Assets');
    // Line breaks in the description are kept on display.
    expect(
      (harness.routeNativeElement as HTMLElement).querySelector(
        'section[aria-labelledby="info-title"] ui-expandable-text span',
      )?.textContent,
    ).toBe('Siemens S7 PLCs reachable from the internet.\nSee the NCSC advisory.');
  });

  it('real Query: the Observables tab shows its empty state', async () => {
    expect(await openReal('/observables')).toContain('No Observables yet');
  });

  it('real Query: the Runs tab shows its empty state', async () => {
    const page = await openReal('/runs');
    expect(page).toContain('No Runs yet');
    expect(page).toContain('Each Run fetches up to 100 Results');
  });

  it('real Query: an Admin edits, and pauses on the latest version', async () => {
    await openReal('');
    const root = harness.routeNativeElement as HTMLElement;
    expect(root.querySelector('a[href$="/edit"]')?.getAttribute('href')).toBe(
      `/queries/${S7_QUERY.id}/edit`,
    );
    const pause = [...root.querySelectorAll('button')].find(
      (b) => b.textContent?.trim() === 'Pause',
    );
    pause?.click();
    const http = TestBed.inject(HttpTestingController);
    const next = async (method: string) => {
      for (let i = 0; i < 50; i++) {
        const found = http.match(
          (r) => r.method === method && r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}`),
        );
        if (found.length) {
          return found[0];
        }
        await new Promise((resolve) => setTimeout(resolve));
      }
      throw new Error(`no ${method}`);
    };
    (await next('GET')).flush(S7_QUERY, { headers: { ETag: '"7"' } });
    const patch = await next('PATCH');
    expect(patch.request.body).toEqual({ status: 'paused' });
    expect(patch.request.headers.get('If-Match')).toBe('"7"');
    patch.flush({ ...S7_QUERY, status: 'paused' }, { headers: { ETag: '"8"' } });
    (await next('GET')).flush({ ...S7_QUERY, status: 'paused' });
    for (let i = 0; i < 5; i++) {
      await new Promise((resolve) => setTimeout(resolve));
      harness.fixture.detectChanges();
    }
    expect(text('ul[aria-label="Query properties"]')).toContain('Paused');
    expect(
      [...root.querySelectorAll('button')].some((b) => b.textContent?.trim() === 'Resume'),
    ).toBe(true);
  });

  it('real Query: an Admin deletes it after confirming and lands on the Queries overview', async () => {
    await openReal('');
    const root = harness.routeNativeElement as HTMLElement;
    root.querySelector<HTMLButtonElement>(`button[aria-label="Delete ${S7_QUERY.name}"]`)?.click();
    for (let i = 0; i < 5; i++) {
      await new Promise((resolve) => setTimeout(resolve));
      harness.fixture.detectChanges();
    }
    const dialog = document.querySelector('hlm-dialog-content');
    expect(dialog?.textContent).toContain(
      'The Observables it found stay in the Observables overview',
    );
    [...(dialog?.querySelectorAll('button') ?? [])]
      .find((b) => b.textContent?.trim() === 'Delete Query')
      ?.click();
    const http = TestBed.inject(HttpTestingController);
    let del;
    for (let i = 0; i < 50 && !del; i++) {
      del = http.match(
        (r) => r.method === 'DELETE' && r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}`),
      )[0];
      await new Promise((resolve) => setTimeout(resolve));
    }
    expect(del).toBeDefined();
    del?.flush(null, { status: 204, statusText: 'No Content' });
    const router = TestBed.inject(Router);
    for (let i = 0; i < 50 && router.url !== '/queries'; i++) {
      await new Promise((resolve) => setTimeout(resolve));
    }
    expect(router.url).toBe('/queries');
  });

  it('real Query: the Alerts tab shows its empty states', async () => {
    const page = await openReal('/alerts');
    expect(page).toContain('No Alert rules yet');
    expect(page).toContain('No open Alerts');
  });

  it('shows a not-found state when the API has no such Query', async () => {
    harness = await RouterTestingHarness.create('/queries/0190a000-0000-7000-8000-000000000000');
    const http = TestBed.inject(HttpTestingController);
    for (let i = 0; i < 50; i++) {
      const found = http.match((r) =>
        r.url.endsWith('/api/v1/queries/0190a000-0000-7000-8000-000000000000'),
      );
      if (found.length) {
        found.forEach((r) =>
          r.flush(
            { type: 'about:blank', title: 'Not Found', status: 404 },
            { status: 404, statusText: 'Not Found' },
          ),
        );
        break;
      }
      await new Promise((resolve) => setTimeout(resolve));
    }
    await new Promise((resolve) => setTimeout(resolve));
    harness.fixture.detectChanges();
    expect(text('h2')).toBe('Query not found');
  });
});

const COMPLETE_RUN: Run = {
  id: 'r1',
  scheduledFor: '2026-11-27T06:00:00Z',
  status: 'succeeded',
  startedAt: '2026-11-27T06:00:01Z',
  finishedAt: '2026-11-27T06:00:05Z',
  pagesDone: 1,
  results: 100,
  totalAvailable: 912,
  capped: true,
  partial: false,
  quotaUsed: 1,
  failedPage: null,
  errorReason: null,
  uniqueObservables: 101,
  newObservables: 101,
  trigger: 'schedule',
};

const OBSERVABLE_PAGE: QueryObservableList = {
  items: [
    {
      type: 'ip',
      value: '198.51.100.7',
      firstSeen: '2026-11-25T06:00:01Z',
      lastSeen: '2026-11-27T06:00:01Z',
      timesSeen: 2,
      matchesAsset: false,
    },
    {
      type: 'port',
      value: '102/tcp',
      firstSeen: '2026-11-25T06:00:01Z',
      lastSeen: '2026-11-27T06:00:01Z',
      timesSeen: 2,
      matchesAsset: false,
    },
  ],
  page: 1,
  pageSize: 25,
  total: 2,
  falsePositives: 0,
  assetMatches: 2,
  facets: {
    types: [
      { value: 'ip', label: 'IP', count: 2 },
      { value: 'port', label: 'Port/service', count: 1 },
    ],
    lastSeen: [{ value: '24h', label: 'Last 24 hours', count: 3 }],
  },
};

describe('Query detail page with Runs and Observables', () => {
  let harness: RouterTestingHarness;
  /** The Observable requests the page made, as URLs with their query params. */
  let observableRequests: string[];

  beforeEach(() => {
    observableRequests = [];
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(TEST_USER, {
          runs: { items: [COMPLETE_RUN], page: 1, pageSize: 50, total: 1 },
          observables: 'backend',
        }),
      ],
    });
  });

  async function openReal(path: string): Promise<string> {
    harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}${path}`);
    const http = TestBed.inject(HttpTestingController);
    for (let i = 0; i < 50; i++) {
      const found = http.match((r) => r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}`));
      if (found.length) {
        found.forEach((r) => r.flush(S7_QUERY));
        break;
      }
      await new Promise((resolve) => setTimeout(resolve));
    }
    for (let i = 0; i < 50; i++) {
      const found = http.match((r) => r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}/observables`));
      found.forEach((r) => {
        observableRequests.push(r.request.urlWithParams);
        r.flush(OBSERVABLE_PAGE);
      });
      if (found.length) {
        break;
      }
      await new Promise((resolve) => setTimeout(resolve));
    }
    for (let i = 0; i < 5; i++) {
      await new Promise((resolve) => setTimeout(resolve));
      harness.fixture.detectChanges();
    }
    return (harness.routeNativeElement as HTMLElement).textContent?.replace(/\s+/g, ' ') ?? '';
  }
  const stats = () =>
    (harness.routeNativeElement as HTMLElement)
      .querySelector('ui-stats')
      ?.textContent?.replace(/\s+/g, ' ') ?? '';

  it('Overview: key numbers (tracked Observables of the Query) and Recent runs from the API', async () => {
    const page = await openReal('');
    expect(stats()).toContain('Total tracked Observables3 across 1 Run');
    expect(stats()).toContain('Observables matching Assets2');
    expect(stats()).toContain('+101');
    expect(observableRequests).toEqual([
      `/api/v1/queries/${S7_QUERY.id}/observables?show=tracked&pageSize=1`,
      `/api/v1/queries/${S7_QUERY.id}/observables?show=all&pageSize=1`,
    ]);
    expect(page).toContain('Last 1 of 1 Runs');
    expect(page).not.toContain('No Results yet');
  });

  it('Observables tab: the first page of tracked Observables, sorted by the server', async () => {
    const page = await openReal('/observables');
    expect(observableRequests).toEqual([
      `/api/v1/queries/${S7_QUERY.id}/observables?show=tracked&page=1&pageSize=25`,
    ]);
    expect(page).toContain('3 Observables from 1 Run');
    const cells = [
      ...(harness.routeNativeElement as HTMLElement).querySelectorAll('tbody tr td .font-mono'),
    ].map((td) => td.textContent?.trim());
    expect(cells).toEqual(['198.51.100.7', '102/tcp']);
    expect(page).not.toContain('Select 198.51.100.7');
  });

  it('Observables tab: sends the filters, sort and page from the URL', async () => {
    const page = await openReal(
      '/observables?show=all&type=ip&seen=24h&q=100&sort=observable.asc&page=2',
    );
    expect(observableRequests).toEqual([
      `/api/v1/queries/${S7_QUERY.id}/observables?show=all&type=ip&lastSeen=24h&q=100&sort=observable.asc&page=2&pageSize=25`,
    ]);
    expect(page).toContain('2 of 3 Observables from 1 Run');
  });

  it('Observables tab: exports the CSV with the filters and sort, without the page', async () => {
    Object.assign(URL, { createObjectURL: vi.fn(() => 'blob:csv'), revokeObjectURL: vi.fn() });
    const names: string[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      names.push(this.download);
    });
    await openReal('/observables?show=all&type=ip&seen=24h&sort=observable.asc&page=2');
    const http = TestBed.inject(HttpTestingController);
    (harness.routeNativeElement as HTMLElement)
      .querySelector<HTMLButtonElement>('ui-export-button button')
      ?.click();
    let req = http.match((r) => r.url.endsWith('/observables/export'))[0];
    for (let i = 0; i < 50 && !req; i++) {
      await new Promise((resolve) => setTimeout(resolve));
      req = http.match((r) => r.url.endsWith('/observables/export'))[0];
    }
    expect(req?.request.urlWithParams).toBe(
      `/api/v1/queries/${S7_QUERY.id}/observables/export?show=all&type=ip&lastSeen=24h&sort=observable.asc`,
    );
    req?.flush('Observable value\n', {
      headers: {
        'Content-Disposition': 'attachment; filename="intelcron-observables-s7-20261203-1015.csv"',
      },
    });
    for (let i = 0; i < 5; i++) {
      await new Promise((resolve) => setTimeout(resolve));
    }
    expect(names).toEqual(['intelcron-observables-s7-20261203-1015.csv']);
    click.mockRestore();
  });
});

describe('Query detail page for a Viewer', () => {
  it('shows no Edit or Pause for a real Query', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role: 'viewer' }),
      ],
    });
    const harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}`);
    const http = TestBed.inject(HttpTestingController);
    for (let i = 0; i < 50; i++) {
      const found = http.match((r) => r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}`));
      if (found.length) {
        found.forEach((r) => r.flush(S7_QUERY));
        break;
      }
      await new Promise((resolve) => setTimeout(resolve));
    }
    for (let i = 0; i < 5; i++) {
      await new Promise((resolve) => setTimeout(resolve));
      harness.fixture.detectChanges();
    }
    const root = harness.routeNativeElement as HTMLElement;
    expect(root.querySelector('h2')?.textContent?.trim()).toBe(S7_QUERY.name);
    expect(root.querySelector('a[href$="/edit"]')).toBeNull();
    expect(
      [...root.querySelectorAll('button')].some((b) => b.textContent?.trim() === 'Pause'),
    ).toBe(false);
    expect(root.querySelector('button[aria-label^="Delete"]')).toBeNull();
  });
});

describe('Query detail page: Run now', () => {
  it('queues a Run, shows it at once, polls while it runs and stops when it ends', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(TEST_USER, { runs: 'backend' }),
      ],
    });
    const harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}`);
    const http = TestBed.inject(HttpTestingController);
    const root = harness.routeNativeElement as HTMLElement;
    const settle = async () => {
      for (let i = 0; i < 5; i++) {
        await new Promise((resolve) => setTimeout(resolve));
        harness.fixture.detectChanges();
      }
    };
    /** Waits up to `ms` for a request; undefined when none came. */
    const next = async (method: string, path: string, ms = 1000) => {
      const until = Date.now() + ms;
      while (Date.now() < until) {
        const found = http.match(
          (r) => r.method === method && r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}${path}`),
        );
        if (found.length) {
          return found[0];
        }
        await new Promise((resolve) => setTimeout(resolve, 10));
      }
      return undefined;
    };
    const runNowButton = () =>
      [...root.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Run now');
    const live = () => root.querySelector('p[aria-live="polite"].sr-only')?.textContent?.trim();

    (await next('GET', ''))?.flush(S7_QUERY);
    (await next('GET', '/runs'))?.flush({ items: [], page: 1, pageSize: 50, total: 0 });
    await settle();
    expect(runNowButton()?.disabled).toBe(false);

    runNowButton()?.click();
    const post = await next('POST', '/runs');
    expect(post?.request.headers.get('Idempotency-Key')).toMatch(/^[0-9a-f-]{36}$/);
    const queued = {
      ...COMPLETE_RUN,
      id: 'r-now',
      status: 'queued' as const,
      trigger: 'manual' as const,
      startedAt: null,
      finishedAt: null,
    };
    post?.flush(queued, { status: 202, statusText: 'Accepted' });
    await settle();
    const firstRow = () =>
      root.querySelector('app-query-runs-list tbody tr')?.textContent?.replace(/\s+/g, ' ');
    expect(firstRow()).toContain('Queued');
    expect(firstRow()).toContain('Run now');
    expect(runNowButton()?.disabled).toBe(true);
    expect(root.textContent).toContain('A Run is queued.');
    expect(live()).toBe('Run queued.');

    // Polling: the next reload of the Runs has it finished.
    const poll = await next('GET', '/runs', 3000);
    expect(poll).toBeDefined();
    poll?.flush({
      items: [{ ...COMPLETE_RUN, id: 'r-now', trigger: 'manual' }],
      page: 1,
      pageSize: 50,
      total: 1,
    });
    (await next('GET', ''))?.flush(S7_QUERY); // the Query reloads (next Run)
    await settle();
    expect(live()).toBe('Run succeeded: 100 Results, 101 new Observables.');
    expect(runNowButton()?.disabled).toBe(false);
    expect(firstRow()).toContain('Succeeded');

    // No Run in progress: no more polling.
    expect(await next('GET', '/runs', 2500)).toBeUndefined();
  }, 15000);

  it('shows a refused Run now as an error toast, not inline', async () => {
    toast.dismiss();
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(TEST_USER, { runs: 'backend' }),
      ],
    });
    const harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}`);
    const http = TestBed.inject(HttpTestingController);
    const root = harness.routeNativeElement as HTMLElement;
    const settle = async () => {
      for (let i = 0; i < 5; i++) {
        await new Promise((resolve) => setTimeout(resolve));
        harness.fixture.detectChanges();
      }
    };
    const next = async (method: string, path: string) => {
      for (let i = 0; i < 100; i++) {
        const found = http.match(
          (r) => r.method === method && r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}${path}`),
        );
        if (found.length) {
          return found[0];
        }
        await new Promise((resolve) => setTimeout(resolve, 10));
      }
      throw new Error(`no ${method} ${path}`);
    };
    const reason =
      "This Query's Connector is disabled. An Admin can enable it on the Connectors page.";

    (await next('GET', '')).flush(S7_QUERY);
    (await next('GET', '/runs')).flush({ items: [], page: 1, pageSize: 50, total: 0 });
    await settle();
    [...root.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Run now')?.click();
    (await next('POST', '/runs')).flush(
      { type: 'about:blank', title: 'Conflict', status: 409, detail: reason },
      { status: 409, statusText: 'Conflict' },
    );
    await settle();

    const toasts = toastState.toasts();
    expect(toasts.map((t) => [t.type, t.title])).toEqual([['error', reason]]);
    expect(root.querySelector('header [role="alert"]')).toBeNull();
    expect(root.querySelector('header')?.textContent).not.toContain(reason);
    expect(root.querySelector('hlm-toaster')?.textContent).toContain(reason);
    toast.dismiss();
  });

  it('does not carry a started Run over to another Query', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(TEST_USER, { runs: 'backend' }),
      ],
    });
    const other = {
      ...S7_QUERY,
      id: '019c1d6e-0000-7000-8000-0000000000c2',
      name: 'Another Query',
    };
    const harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}`);
    const http = TestBed.inject(HttpTestingController);
    const root = harness.routeNativeElement as HTMLElement;
    const settle = async () => {
      for (let i = 0; i < 5; i++) {
        await new Promise((resolve) => setTimeout(resolve));
        harness.fixture.detectChanges();
      }
    };
    const answer = async (method: string, url: string, body: object, status = 200) => {
      for (let i = 0; i < 100; i++) {
        const found = http.match((r) => r.method === method && r.url.endsWith(url));
        if (found.length) {
          found.forEach((r) => r.flush(body, { status, statusText: 'OK' }));
          return;
        }
        await new Promise((resolve) => setTimeout(resolve, 10));
      }
      throw new Error(`no ${method} ${url}`);
    };
    const noRuns = { items: [], page: 1, pageSize: 50, total: 0 };
    const runNowButton = () =>
      [...root.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Run now');

    await answer('GET', `/api/v1/queries/${S7_QUERY.id}`, S7_QUERY);
    await answer('GET', `/api/v1/queries/${S7_QUERY.id}/runs`, noRuns);
    await settle();
    runNowButton()?.click();
    await answer(
      'POST',
      `/api/v1/queries/${S7_QUERY.id}/runs`,
      {
        ...COMPLETE_RUN,
        id: 'r-now',
        status: 'queued',
        trigger: 'manual',
        startedAt: null,
        finishedAt: null,
      },
      202,
    );
    await settle();
    expect(root.textContent).toContain('A Run is queued.');

    // Another Query: the same page is reused with a new route parameter.
    await harness.navigateByUrl(`/queries/${other.id}`);
    await answer('GET', `/api/v1/queries/${other.id}`, other);
    await answer('GET', `/api/v1/queries/${other.id}/runs`, noRuns);
    await settle();
    expect(root.querySelector('h2')?.textContent?.trim()).toBe('Another Query');
    expect(root.textContent).not.toContain('A Run is queued.');
    expect(runNowButton()?.disabled).toBe(false);
    expect(root.querySelector('p[aria-live="polite"].sr-only')?.textContent?.trim()).toBe('');
  }, 15000);
});
