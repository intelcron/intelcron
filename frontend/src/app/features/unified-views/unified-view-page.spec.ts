import { TestBed } from '@angular/core/testing';
import { isFalsePositiveForAll } from '../../mock/false-positives';
import { observableKey } from '../../mock/org-observables';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import {
  contributions,
  getMockUnifiedViewDetail,
  newObservablesSince,
  viewTrend,
} from '../../mock/unified-view';
import { HttpTestingController } from '@angular/common/http/testing';
import type { UnifiedView, ViewObservableList } from '../../data-access/unified-views-api';
import type { Me } from '../../api/generated/models/me';
import { provideSignedIn, TEST_USER } from '../../testing/auth';
import { DANFOSS_QUERY, OT_VIEW, QUERY_TREE, queryList, S7_QUERY } from '../../testing/queries';

describe('Unified view mock', () => {
  const detail = () => getMockUnifiedViewDetail('v-ot-remote-access');

  it('records which member found each Observable first, and only members', () => {
    const d = detail();
    const ids = d?.queries.map((q) => q.id) ?? [];
    expect(ids).toHaveLength(3);
    for (const observable of d?.observables ?? []) {
      expect(observable.queryIds).toContain(observable.firstFoundBy);
      expect(observable.queryIds.every((id) => ids.includes(id))).toBe(true);
    }
  });

  it('splits each member contribution into unique and shared Observables', () => {
    const d = detail();
    if (!d) throw new Error('missing view');
    const c = contributions(d);
    const uniqueTotal = c.reduce((n, x) => n + x.unique, 0);
    expect(uniqueTotal).toBe(d.observables.filter((i) => i.queryIds.length === 1).length);
    c.forEach((x) => expect(x.unique).toBeLessThanOrEqual(x.found));
  });

  it('builds a daily trend whose new Observables add up', () => {
    const d = detail();
    if (!d) throw new Error('missing view');
    const trend = viewTrend(d, 7);
    expect(trend).toHaveLength(7);
    expect(trend.reduce((n, p) => n + p.newObservables, 0)).toBeLessThanOrEqual(
      newObservablesSince(d, 7),
    );
  });
});

describe('Unified view detail page', () => {
  let harness: RouterTestingHarness;
  const page = () =>
    (harness.routeNativeElement as HTMLElement).querySelector(
      'app-unified-view-page',
    ) as HTMLElement;
  const text = (el: Element | null | undefined) =>
    el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

  async function open(url: string): Promise<void> {
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn()],
    });
    harness = await RouterTestingHarness.create(url);
    await harness.fixture.whenStable();
  }

  it('shows name, author, members, Connectors and the tabs; opens on Overview', async () => {
    await open('/unified-views/v-danfoss-nl');
    expect(TestBed.inject(Router).url).toBe('/unified-views/v-danfoss-nl/overview');
    expect(text(page().querySelector('h2'))).toBe('Danfoss fridges exposed in NL');
    const props = text(page().querySelector('ul[aria-label="Unified view properties"]'));
    expect(props).toContain('Author:Jane Doe');
    expect(props).toContain('2 Queries');
    expect(props).toContain('Connector:Shodan');
    expect(props).toContain('Connector:Censys');
    expect(text(page().querySelector('nav[hlmBreadcrumb]'))).toContain('Danfoss refrigeration');
    const tabs = [...page().querySelectorAll('nav[aria-label="Unified view sections"] a')].map(
      (a) => a.textContent?.trim(),
    );
    expect(tabs).toEqual(['Overview', 'Observables', 'Queries', 'Assets', 'Alerts']);
  });

  it('Overview shows key numbers, who found what, member Events (de-duplicated) and members', async () => {
    await open('/unified-views/v-danfoss-nl/overview');
    const overview = page().querySelector('app-unified-view-overview') as HTMLElement;
    const numbers = [...overview.querySelectorAll('ui-stats[aria-label="Key numbers"] dt')].map(
      (p) => text(p),
    );
    expect(numbers).toEqual([
      'Distinct Observables',
      'Overlap',
      'New Observables (7 days)',
      'Open alerts',
    ]);

    const bars = [...overview.querySelectorAll('app-contribution-bars li')];
    expect(bars).toHaveLength(2);
    expect(text(bars[0])).toContain('Danfoss AK-SM web UI');
    expect(text(bars[0])).toMatch(/\d+ Observables/);
    expect(text(bars[0])).toMatch(/\d+ only here · \d+ also found by others/);

    // The NCSC advisory sits on both Danfoss Queries; it is listed once, from both.
    const events = [
      ...overview.querySelectorAll('section[aria-labelledby="view-events-title"] li'),
    ];
    expect(events).toHaveLength(2);
    expect(text(events[1])).toContain('NCSC advisory');
    expect(text(events[1])).toContain('from Danfoss AK-SM web UI, Danfoss HTML title (NL)');
    // Two charts (distinct, new), both marking the Events in range.
    const charts = [...overview.querySelectorAll('ui-time-series-chart')];
    expect(charts.map((c) => c.querySelector('[role="img"]')?.getAttribute('aria-label'))).toEqual([
      'Distinct Observables per day',
      'New Observables per day',
    ]);
    for (const chart of charts) {
      expect(text(chart.querySelector('figcaption'))).toContain('Events: CVE-2026-XXXXX');
    }
    expect(text(overview.querySelector('#view-trend-title'))).toBe('Observables');

    expect(overview.querySelectorAll('section[aria-labelledby="members-title"] li')).toHaveLength(
      2,
    );
  });

  it('Observables tab lists distinct Observables with Found by and filters on it from the URL', async () => {
    const d = getMockUnifiedViewDetail('v-danfoss-nl');
    const shared = d?.observables.filter((i) => i.queryIds.length > 1).length ?? 0;
    await open('/unified-views/v-danfoss-nl/observables');
    const observables = () => page().querySelector('app-unified-view-observables') as HTMLElement;
    const headers = [...observables().querySelectorAll('th')].map((th) => th.textContent?.trim());
    expect(headers).toEqual([
      'Observable',
      'Type',
      'Found by',
      'First found by',
      'First seen',
      'Last seen',
    ]);
    const fp =
      d?.observables.filter((i) =>
        isFalsePositiveForAll(observableKey(i.type, i.value), i.queryIds),
      ).length ?? 0;
    expect(fp).toBeGreaterThan(0);
    expect(observables().querySelectorAll('tbody tr')).toHaveLength(
      (d?.observables.length ?? 0) - fp,
    );
    expect(observables().querySelector('[hlmCardDescription]')?.textContent).toContain(
      `${fp} false positives hidden`,
    );

    await harness.navigateByUrl('/unified-views/v-danfoss-nl/observables?fp=only');
    await harness.fixture.whenStable();
    expect(observables().querySelectorAll('tbody tr[data-false-positive]')).toHaveLength(fp);

    await harness.navigateByUrl('/unified-views/v-danfoss-nl/observables?found=all&fp=include');
    await harness.fixture.whenStable();
    const rows = [...observables().querySelectorAll('tbody tr')];
    expect(rows).toHaveLength(shared);
    expect(
      [...rows[0].querySelectorAll('td:nth-child(3) li')].map((li) => li.textContent?.trim()),
    ).toEqual(['Shodan', 'Censys']);
  });

  it('shows a not-found state for an unknown id', async () => {
    await open('/unified-views/v-does-not-exist');
    expect(text(page().querySelector('h2'))).toBe('Unified view not found');
  });
});

const MODBUS_QUERY = {
  ...DANFOSS_QUERY,
  id: '019c1d6e-0000-7000-8000-0000000000b9',
  name: 'Modbus on Censys',
  connector: 'censys' as const,
  trackedTypes: ['domain' as const],
};

describe('Unified view page for a real view', () => {
  let harness: RouterTestingHarness;
  const root = () => harness.routeNativeElement as HTMLElement;
  const text = () => root().textContent?.replace(/\s+/g, ' ') ?? '';
  const tick = () => new Promise((resolve) => setTimeout(resolve));

  /** Opens a real view and answers GET /api/v1/unified-views/{id} with the view or a 404. */
  async function openReal(
    path: string,
    view: UnifiedView | 404 = OT_VIEW,
    user: Me = TEST_USER,
  ): Promise<void> {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(user, {
          queryTree: QUERY_TREE,
          queryList: queryList([S7_QUERY, DANFOSS_QUERY, MODBUS_QUERY]),
        }),
      ],
    });
    harness = await RouterTestingHarness.create(`/unified-views/${OT_VIEW.id}${path}`);
    const http = TestBed.inject(HttpTestingController);
    for (let i = 0; i < 50; i++) {
      const found = http.match((r) => r.url.endsWith(`/api/v1/unified-views/${OT_VIEW.id}`));
      if (found.length) {
        found.forEach((r) =>
          view === 404
            ? r.flush({ title: 'Not found' }, { status: 404, statusText: 'Not Found' })
            : r.flush(view, { headers: { ETag: '"1"' } }),
        );
        break;
      }
      await tick();
    }
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
  }

  it('shows the header from the API: name, Folder, author and Queries (no Connector badges)', async () => {
    await openReal('');
    expect(root().querySelector('h2')?.textContent?.trim()).toBe('OT in NL');
    const props = root().querySelector('ul[aria-label="Unified view properties"]')?.textContent;
    expect(props).toContain('Ana Analyst');
    expect(props).toContain('2 Queries');
    expect(props).not.toContain('Connector:');
    expect(root().querySelector('nav[hlmBreadcrumb]')?.textContent).toContain('OT');
    // Cut off in the breadcrumb (full name on hover), never in the title.
    const current = root().querySelector('[hlmBreadcrumbPage]');
    expect(current?.classList).toContain('truncate');
    expect(current?.getAttribute('title')).toBe('OT in NL');
    expect(root().querySelector('h2')?.classList).not.toContain('truncate');
    expect(text()).not.toContain('needs at least 2 Queries');
  });

  it('lists the member Queries on the Queries tab, with links and Paused', async () => {
    await openReal('/queries');
    const items = [...root().querySelectorAll('app-live-view-tab li')];
    expect(items.map((li) => li.querySelector('a')?.textContent?.trim())).toEqual([
      'Danfoss AK-SM',
      'S7comm on port 102 (NL)',
    ]);
    expect(items[0].textContent).toContain('Paused');
    expect(items[1].querySelector('a')?.getAttribute('href')).toContain('/queries/');
  });

  it('shows an empty state on the Alerts tab', async () => {
    await openReal('/alerts');
    expect(root().querySelector('app-live-view-tab')?.textContent).toContain('No Alert rules yet');
  });

  /** Answers the Observables tab's request with a list and returns the URL it was sent with. */
  async function answerObservables(list: ViewObservableList): Promise<string> {
    const http = TestBed.inject(HttpTestingController);
    for (let i = 0; i < 50; i++) {
      const found = http.match((r) =>
        r.url.endsWith(`/api/v1/unified-views/${OT_VIEW.id}/observables`),
      );
      if (found.length) {
        const sent = found[0].request.urlWithParams;
        found.forEach((r) => r.flush(list));
        for (let j = 0; j < 5; j++) {
          await tick();
          harness.fixture.detectChanges();
        }
        return sent;
      }
      await tick();
    }
    throw new Error('no request for the view Observables');
  }

  const member = (q: (typeof OT_VIEW.members)[number]) => ({
    id: q.id,
    name: q.name,
    connector: q.connector,
  });
  const ObservableS: ViewObservableList = {
    items: [
      {
        type: 'ip',
        value: '192.0.2.2',
        firstSeen: '2026-11-29T06:00:00Z',
        lastSeen: '2026-11-30T06:00:00Z',
        foundBy: OT_VIEW.members.map(member),
        firstFoundBy: member(OT_VIEW.members[1]),
        falsePositive: false,
        matchesAsset: false,
      },
    ],
    page: 1,
    pageSize: 50,
    total: 1,
    falsePositives: 2,
    assetMatches: 0,
    facets: {
      types: [{ value: 'ip', label: 'IP', count: 1 }],
      connectors: [{ value: 'shodan', label: 'Shodan', count: 1 }],
      found: [{ value: 'several', label: 'Several Queries', count: 1 }],
    },
  };

  it('lists the view Observables from the API with Found by and First found by', async () => {
    await openReal('/observables');
    const sent = await answerObservables(ObservableS);
    expect(sent).toContain('show=tracked');
    const row = root().querySelector('app-view-observables-table tbody tr');
    const cells = [...(row?.querySelectorAll('td') ?? [])].map((td) =>
      td.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(cells[0]).toBe('192.0.2.2');
    expect(
      [...(row?.querySelectorAll('td:nth-child(3) li span') ?? [])].map((b) =>
        b.getAttribute('title'),
      ),
    ).toEqual(['Danfoss AK-SM', 'S7comm on port 102 (NL)']);
    expect(cells[3]).toBe('S7comm on port 102 (NL)');
    const header = root()
      .querySelector('#view-observables-title')
      ?.parentElement?.textContent?.replace(/\s+/g, ' ');
    expect(header).toContain('1 Observables');
    expect(header).toContain('2 false positives hidden');
    expect(text()).toContain('Tracked: IP, Port/service');
  });

  it('opens the same Observable side panel as the overview on a row click', async () => {
    await openReal('/observables');
    await answerObservables(ObservableS);
    (
      root().querySelector('app-view-observables-table tbody tr td:last-child') as HTMLElement
    ).click();
    const http = TestBed.inject(HttpTestingController);
    let req = http.match((r) => r.url.endsWith('/api/v1/observable-sightings'))[0];
    for (let i = 0; i < 50 && !req; i++) {
      await tick();
      req = http.match((r) => r.url.endsWith('/api/v1/observable-sightings'))[0];
    }
    expect(req.request.urlWithParams).toBe('/api/v1/observable-sightings?type=ip&value=192.0.2.2');
    req.flush({
      type: 'ip',
      value: '192.0.2.2',
      firstSeen: '2026-11-29T06:00:00Z',
      lastSeen: '2026-11-30T06:00:00Z',
      queries: OT_VIEW.members.map((m) => ({
        ...member(m),
        firstSeen: '2026-11-29T06:00:00Z',
        lastSeen: '2026-11-30T06:00:00Z',
        timesSeen: 1,
        deleted: false,
      })),
    });
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
    const sheet =
      document.querySelector('hlm-sheet-content')?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(sheet).toContain('192.0.2.2');
    expect(sheet).toContain('Found by 2 Queries');
    expect(sheet).toContain('Danfoss AK-SM');
  });

  it('exports the view Observables as CSV with the filters and sort, without the page', async () => {
    Object.assign(URL, { createObjectURL: vi.fn(() => 'blob:csv'), revokeObjectURL: vi.fn() });
    const names: string[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      names.push(this.download);
    });
    await openReal('/observables?connector=shodan&found=several&sort=queries.desc&page=2');
    await answerObservables(ObservableS);
    root().querySelector<HTMLButtonElement>('ui-export-button button')?.click();
    const http = TestBed.inject(HttpTestingController);
    let req = http.match((r) => r.url.endsWith('/observables/export'))[0];
    for (let i = 0; i < 50 && !req; i++) {
      await tick();
      req = http.match((r) => r.url.endsWith('/observables/export'))[0];
    }
    expect(req?.request.urlWithParams).toBe(
      `/api/v1/unified-views/${OT_VIEW.id}/observables/export?show=tracked&connector=shodan&found=several&sort=queries.desc`,
    );
    req?.flush('Observable value\n', {
      headers: {
        'Content-Disposition': 'attachment; filename="intelcron-observables-ot-20261203-1015.csv"',
      },
    });
    for (let i = 0; i < 5; i++) {
      await tick();
    }
    expect(names).toEqual(['intelcron-observables-ot-20261203-1015.csv']);
    click.mockRestore();
  });

  it('sends the Observables tab filters, sort and page from the URL', async () => {
    await openReal(
      '/observables?show=all&type=ip&connector=shodan&found=several&fp=only&q=192&sort=queries.desc&page=2',
    );
    const params = new URL(await answerObservables(ObservableS), 'http://x').searchParams;
    expect(
      ['show', 'type', 'connector', 'found', 'fp', 'q', 'sort', 'page'].map((k) => params.get(k)),
    ).toEqual(['all', 'ip', 'shodan', 'several', 'only', '192', 'queries.desc', '2']);
  });

  const isoDay = (daysAgo: number) =>
    new Date(Date.now() - daysAgo * 86_400_000).toISOString().slice(0, 10);

  /**
   * Answers the Overview's summary, trend and Events requests (every trend with `days`: days ago with
   * Observables); returns the trend requests' URLs.
   */
  async function answerOverview(days: number[] = [0]): Promise<string[]> {
    const http = TestBed.inject(HttpTestingController);
    const base = `/api/v1/unified-views/${OT_VIEW.id}`;
    const trendUrls: string[] = [];
    for (let i = 0; i < 50; i++) {
      for (const r of http.match((req) => req.url.startsWith(base) && req.url !== base)) {
        if (r.request.url.endsWith('/summary')) {
          r.flush({
            distinct: 1234,
            overlapPct: 25,
            newObservables7d: 7,
            members: OT_VIEW.members.map((m, j) => ({
              query: { id: m.id, name: m.name, connector: m.connector },
              found: 800 - j * 100,
              unique: 300,
            })),
          });
        } else if (r.request.url.endsWith('/trend')) {
          trendUrls.push(r.request.urlWithParams);
          r.flush({ days: days.map((n) => ({ date: isoDay(n), distinct: 900, new: 3 })) });
        } else if (r.request.url.endsWith('/events')) {
          r.flush({
            items: [
              {
                query: { id: S7_QUERY.id, name: S7_QUERY.name, connector: 'shodan' },
                event: {
                  id: '019c1d6e-0000-7000-8000-0000000000d1',
                  name: 'NCSC advisory',
                  date: new Date().toISOString().slice(0, 10),
                  category: 'advisory',
                  exposure: null,
                  createdAt: '2026-11-30T10:00:00Z',
                  updatedAt: '2026-11-30T10:00:00Z',
                },
              },
            ],
          });
        }
      }
      await tick();
    }
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
    return trendUrls;
  }

  const pressed = (label: string) =>
    root().querySelector(`button[aria-label="${label}"]`)?.getAttribute('aria-pressed');

  it('opens the trend on "All" (400 days with today, one request) with Observables on a few days', async () => {
    await openReal('/overview');
    const urls = await answerOverview([0, 1]);
    expect(urls).toEqual([expect.stringContaining(`from=${isoDay(399)}&to=${isoDay(0)}`)]);
    expect(pressed('All time')).toBe('true');
    expect(root().querySelectorAll('ui-time-series-chart')).toHaveLength(2);
  });

  it('opens the trend on the last 7 days with Observables on more days', async () => {
    await openReal('/overview');
    const urls = await answerOverview([0, 1, 2, 3, 4]);
    expect(urls).toHaveLength(2);
    expect(urls[1]).toContain(`from=${isoDay(7)}&to=${isoDay(0)}`);
    expect(pressed('Last 7 days')).toBe('true');
    expect(pressed('All time')).toBe('false');
  });

  it('shows the Overview: key numbers, the trend with Events, and who found what', async () => {
    await openReal('/overview');
    const [trendUrl] = await answerOverview();
    expect(trendUrl).toMatch(/from=\d{4}-\d{2}-\d{2}&to=\d{4}-\d{2}-\d{2}/);
    const stats = root().querySelector('ui-stats')?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(stats).toContain('1,234');
    expect(stats).toContain('25%');
    expect(stats).toMatch(/New Observables \(7 days\)\s*7/);
    expect(text()).toContain('NCSC advisory');
    expect(text()).toContain('on S7comm on port 102 (NL)');
    expect(text()).toContain('Too early to compare');
    const bars =
      root().querySelector('app-contribution-bars')?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(bars).toContain('Danfoss AK-SM');
    expect(bars).toContain('800 Observables');
    expect(bars).toContain('300 only here');
    const info = [
      ...root().querySelectorAll(
        'section[aria-labelledby="view-info-title"] dt, section[aria-labelledby="view-info-title"] dd',
      ),
    ].map((el) => el.textContent?.replace(/\s+/g, ' ').trim());
    expect(info).toEqual(['Author', 'Ana Analyst', 'Description', 'No description']);
  });

  it('asks for another Query when a member was deleted', async () => {
    await openReal('', {
      ...OT_VIEW,
      members: OT_VIEW.members.slice(0, 1),
      connectors: ['shodan'],
    });
    expect(text()).toContain('a Unified view needs at least 2 Queries');
  });

  it('shows not found for a 404', async () => {
    await openReal('', 404);
    expect(root().querySelector('h2')?.textContent?.trim()).toBe('Unified view not found');
  });

  /** Waits for one request, answers it and lets the page settle; returns the request. */
  async function answer(
    match: (method: string, url: string) => boolean,
    body: object | null,
    init: { status?: number; statusText?: string; headers?: Record<string, string> } = {},
  ) {
    const http = TestBed.inject(HttpTestingController);
    for (let i = 0; i < 50; i++) {
      const [req] = http.match((r) => match(r.method, r.url));
      if (req) {
        req.flush(body, init);
        await settle();
        return req.request;
      }
      await tick();
    }
    throw new Error('no matching request');
  }
  async function settle(): Promise<void> {
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
  }
  const button = (scope: ParentNode, label: string) =>
    [...scope.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === label,
    );
  const dialog = () => document.querySelector('hlm-dialog-content') as HTMLElement;
  const THREE: UnifiedView = {
    ...OT_VIEW,
    members: [
      ...OT_VIEW.members,
      {
        id: MODBUS_QUERY.id,
        name: MODBUS_QUERY.name,
        connector: 'censys',
        status: 'active',
        trackedTypes: ['ip'],
        addedAt: '2026-11-30T11:00:00Z',
      },
    ],
    connectors: ['censys', 'shodan'],
  };

  it('renames, describes and moves the view with If-Match, and shows the new name', async () => {
    await openReal('');
    button(root(), 'Edit')?.click();
    await settle();
    const name = dialog().querySelector<HTMLInputElement>('#edit-view-name');
    expect(name?.value).toBe('OT in NL');
    if (name) {
      name.value = 'OT (NL)';
      name.dispatchEvent(new Event('input'));
    }
    const description = dialog().querySelector<HTMLTextAreaElement>('#edit-view-description');
    expect(description?.value).toBe('');
    if (description) {
      description.value = ' PLCs\nand fridges ';
      description.dispatchEvent(new Event('input'));
    }
    button(dialog(), 'Save')?.click();
    const req = await answer(
      (m, u) => m === 'PATCH' && u.endsWith(`/unified-views/${OT_VIEW.id}`),
      { ...OT_VIEW, name: 'OT (NL)' },
      { headers: { ETag: '"2"' } },
    );
    expect(req.headers.get('If-Match')).toBe('"1"');
    expect(req.body).toEqual({
      name: 'OT (NL)',
      description: 'PLCs\nand fridges',
      folderId: OT_VIEW.folderId,
    });
    expect(root().querySelector('h2')?.textContent?.trim()).toBe('OT (NL)');
  });

  it('says so when the view was changed meanwhile (412)', async () => {
    await openReal('');
    button(root(), 'Edit')?.click();
    await settle();
    button(dialog(), 'Save')?.click();
    await answer(
      (m) => m === 'PATCH',
      {
        title: 'Precondition Failed',
        status: 412,
        detail: 'This Unified view was changed meanwhile.',
      },
      { status: 412, statusText: 'Precondition Failed' },
    );
    expect(dialog().querySelector('[role="alert"]')?.textContent).toContain('changed meanwhile');
  });

  it('adds a Query that is not a member yet', async () => {
    await openReal('/queries');
    button(root(), 'Add Query')?.click();
    await settle();
    const options = [...dialog().querySelectorAll<HTMLLabelElement>('ul label')];
    expect(options.map((l) => l.textContent?.includes('Modbus'))).toEqual([true]);
    options[0].click();
    await settle();
    expect(dialog().textContent).toContain('shares no Observable type');
    button(dialog(), 'Add 1 Query')?.click();
    const req = await answer((m, u) => m === 'POST' && u.endsWith('/members'), THREE, {
      headers: { ETag: '"2"' },
    });
    expect(req.body).toEqual({ queryIds: [MODBUS_QUERY.id] });
    expect(root().querySelectorAll('app-live-view-tab li')).toHaveLength(3);
  });

  it('removes a member after confirming how many Observables only it found; not below two', async () => {
    await openReal('/queries', THREE);
    const removeButtons = () => [
      ...root().querySelectorAll<HTMLButtonElement>(
        'app-live-view-tab button[aria-label^="Remove"]',
      ),
    ];
    expect(removeButtons()).toHaveLength(3);
    removeButtons()[2].click();
    await settle();
    await answer((m, u) => m === 'GET' && u.endsWith('/summary'), {
      distinct: 10,
      overlapPct: 0,
      newObservables7d: 0,
      members: THREE.members.map((m) => ({
        query: { id: m.id, name: m.name, connector: m.connector },
        found: 5,
        unique: m.id === MODBUS_QUERY.id ? 4 : 1,
      })),
    });
    expect(dialog().textContent?.replace(/\s+/g, ' ')).toContain(
      '4 Observables that only this Query found disappear',
    );
    button(dialog(), 'Remove')?.click();
    await answer((m, u) => m === 'DELETE' && u.endsWith(`/members/${MODBUS_QUERY.id}`), OT_VIEW, {
      headers: { ETag: '"3"' },
    });
    expect(removeButtons()).toHaveLength(2);
    expect(removeButtons().every((b) => b.disabled)).toBe(true);
    expect(text()).toContain('add one before removing another');
  });

  it('deletes the view after confirmation and goes to the overview', async () => {
    await openReal('');
    root().querySelector<HTMLButtonElement>('button[aria-label="More actions"]')?.click();
    await settle();
    [...document.querySelectorAll<HTMLButtonElement>('[hlmDropdownMenuItem]')]
      .find((b) => b.textContent?.includes('Delete Unified view'))
      ?.click();
    await settle();
    expect(dialog().textContent).toContain('its Queries keep running');
    button(dialog(), 'Delete Unified view')?.click();
    await answer((m, u) => m === 'DELETE' && u.endsWith(`/unified-views/${OT_VIEW.id}`), null, {
      status: 204,
      statusText: 'No Content',
    });
    const router = TestBed.inject(Router);
    for (let i = 0; i < 50 && router.url !== '/unified-views'; i++) {
      await tick();
    }
    expect(router.url).toBe('/unified-views');
  });

  it('offers no changes to a Viewer or an Analyst who is not the author', async () => {
    for (const role of ['viewer', 'analyst'] as const) {
      TestBed.resetTestingModule();
      await openReal('/queries', THREE, { ...TEST_USER, role });
      expect(button(root(), 'Edit')).toBeUndefined();
      expect(root().querySelector('button[aria-label^="Remove"]')).toBeNull();
    }
  });
});
