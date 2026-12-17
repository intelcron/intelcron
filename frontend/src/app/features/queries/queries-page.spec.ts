import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import { provideSignedIn } from '../../testing/auth';
import { DANFOSS_QUERY, queryList, S7_QUERY } from '../../testing/queries';

describe('Queries overview page', () => {
  let harness: RouterTestingHarness;
  const http = () => TestBed.inject(HttpTestingController);
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  const settle = async () => {
    await tick();
    harness.fixture.detectChanges();
    await tick();
  };
  const page = () =>
    (harness.routeNativeElement as HTMLElement).querySelector('app-queries-page') as HTMLElement;
  const rows = () => [
    ...page().querySelectorAll<HTMLTableRowElement>('app-queries-table tbody tr'),
  ];
  const names = () => rows().map((r) => r.querySelector('td a')?.textContent?.trim());
  const summary = () => page().querySelector('#queries-title + p')?.textContent?.trim();

  /** Waits for the page's GET /api/v1/queries and answers it; returns the request's query params. */
  async function answerList(list = queryList()) {
    for (let i = 0; i < 50; i++) {
      const found = http().match((r) => r.url.endsWith('/api/v1/queries'));
      if (found.length) {
        const params = found[0].request.params;
        found.forEach((r) => r.flush(list));
        await settle();
        return params;
      }
      await tick();
    }
    throw new Error('no request to /api/v1/queries');
  }

  async function open(url: string) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(undefined, { queryList: 'backend' }),
      ],
    });
    harness = await RouterTestingHarness.create(url);
    return answerList();
  }

  afterEach(() => http().verify());

  it('lists the Queries from the API with name, labels, status, Connector, Schedule and author', async () => {
    await open('/queries');
    expect(summary()).toBe('2 Queries');
    expect([...page().querySelectorAll('thead th')].map((th) => th.textContent?.trim())).toEqual([
      'Name',
      'Labels',
      'Status',
      'Connector',
      'Schedule',
      'Author',
      'Last Run',
    ]);
    const s7 =
      rows()
        .find((r) => r.textContent?.includes(S7_QUERY.name))
        ?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(s7).toContain('OT');
    expect(s7).toContain('Active');
    expect(s7).toContain('Shodan');
    expect(s7).toContain('Every 6 hours');
    expect(s7).toContain('AA Ana Analyst');
    expect(s7).toContain('Never');
    const danfoss =
      rows().find((r) => r.textContent?.includes(DANFOSS_QUERY.name))?.textContent ?? '';
    expect(danfoss).toContain('Custom (0 6 * * 1-5)');
    expect(danfoss).toContain('Paused');
    // Last Run: when its last Run ended, from the API (S7 never ran).
    expect(danfoss).not.toContain('Never');
    expect(danfoss).toMatch(/\d+ (min|h|d|mo|y)\w* ago/);
    // A long name is cut off to the column width, with the full name on hover.
    const link = page().querySelector(`tbody a[title="${S7_QUERY.name}"]`);
    expect(link?.classList).toContain('truncate');
  });

  it('sorts by name (default ascending) and toggles with the header button, in the URL', async () => {
    await open('/queries');
    expect(names()).toEqual([DANFOSS_QUERY.name, S7_QUERY.name]);
    [...page().querySelectorAll<HTMLButtonElement>('thead button')]
      .find((b) => b.textContent?.includes('Name'))
      ?.click();
    await settle();
    expect(names()).toEqual([S7_QUERY.name, DANFOSS_QUERY.name]);
    expect(TestBed.inject(Router).url).toBe('/queries?sort=name.desc');
    // The sort is the table's own (the API returns all Queries): no new request.
    expect(http().match((r) => r.url.endsWith('/api/v1/queries'))).toEqual([]);
  });

  it('reads the sort from the URL, and ignores an unknown one', async () => {
    await open('/queries?sort=name.desc');
    expect(names()).toEqual([S7_QUERY.name, DANFOSS_QUERY.name]);
    const sorted = page().querySelector('thead th[aria-sort]');
    expect(sorted?.getAttribute('aria-sort')).toBe('descending');
    expect(sorted?.textContent).toContain('Name');

    await harness.navigateByUrl('/queries?sort=labels.asc&connector=bogus');
    await settle();
    expect(names()).toEqual([DANFOSS_QUERY.name, S7_QUERY.name]);
  });

  it('keeps the sort and writes the filters to the URL when filters are applied', async () => {
    await open('/queries?sort=lastRun.desc');
    page().querySelector<HTMLButtonElement>('ui-filter-dialog button')?.click();
    await settle();
    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    [...dialog.querySelectorAll<HTMLElement>('label')]
      .find((l) => l.textContent?.includes('Paused'))
      ?.click();
    [...dialog.querySelectorAll<HTMLButtonElement>('button')]
      .find((b) => b.textContent?.trim() === 'Apply')
      ?.click();
    const params = await answerList(queryList([DANFOSS_QUERY]));
    expect(params.get('status')).toBe('paused');
    expect(TestBed.inject(Router).url).toBe('/queries?sort=lastRun.desc&status=paused');
  });

  it('sends the filters from the URL to the API and counts against all Queries', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(undefined, { queryList: 'backend' }),
      ],
    });
    harness = await RouterTestingHarness.create(
      '/queries?connector=shodan&label=OT,NL&status=active&q=siemens',
    );
    const params = await answerList(queryList([S7_QUERY]));
    expect(params.get('connector')).toBe('shodan');
    expect(params.get('label')).toBe('OT,NL');
    expect(params.get('status')).toBe('active');
    expect(params.get('q')).toBe('siemens');
    expect(params.get('pageSize')).toBe('200');
    expect(summary()).toBe('1 of 2 Queries');
    expect(names()).toEqual([S7_QUERY.name]);
  });

  it('offers the filter options (with counts) from the API', async () => {
    await open('/queries');
    page().querySelector<HTMLButtonElement>('ui-filter-dialog button')?.click();
    await settle();
    const dialog =
      document.querySelector('hlm-dialog-content')?.textContent?.replace(/\s+/g, ' ') ?? '';
    for (const option of ['Shodan', 'Ana Analyst', 'Ada Admin', 'OT', 'NL', 'Active', 'Paused']) {
      expect(dialog).toContain(option);
    }
  });

  it('shows an empty state with a link to create the first Query', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(undefined, { queryList: 'backend' }),
      ],
    });
    harness = await RouterTestingHarness.create('/queries');
    await answerList(queryList([]));
    expect(page().textContent).toContain('No Queries yet.');
    expect(page().querySelector('a[href="/queries/new"]')).not.toBeNull();
  });

  it('opens the Query page from the name link or a click anywhere on the row', async () => {
    await open('/queries');
    rows()[1].querySelector<HTMLElement>('td:nth-child(3)')?.click();
    // The Query page is lazy-loaded: loading its chunk can take a while on a cold run.
    for (let i = 0; i < 500 && TestBed.inject(Router).url === '/queries'; i++) {
      await tick();
    }
    expect(TestBed.inject(Router).url).toBe(`/queries/${S7_QUERY.id}/overview`);
    http()
      .match((r) => r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}`))
      .forEach((r) => r.flush(S7_QUERY));
  });
});
