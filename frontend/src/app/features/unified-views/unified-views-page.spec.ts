import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import { getMockUnifiedViewDetail, overlapPct } from '../../mock/unified-view';
import { HttpTestingController } from '@angular/common/http/testing';
import type { UnifiedViewList } from '../../data-access/unified-views-api';
import { provideSignedIn } from '../../testing/auth';
import { OT_VIEW } from '../../testing/queries';

const SECOND: UnifiedViewList['items'][number] = {
  ...OT_VIEW,
  id: '019c1d6e-0000-7000-8000-0000000000e2',
  name: 'Modbus everywhere',
  folderId: null,
  members: OT_VIEW.members.map((m) => ({ ...m, status: 'active' as const })),
  updatedAt: '2026-11-29T10:00:00Z',
};
const LIST: UnifiedViewList = {
  items: [{ ...OT_VIEW, observableCounts: { distinct: 1234, overlapPct: 25 } }, SECOND],
  page: 1,
  pageSize: 200,
  total: 2,
  facets: {
    connectors: [{ value: 'shodan', label: 'shodan', count: 2 }],
    authors: [{ value: OT_VIEW.author.id, label: 'Ana Analyst', count: 2 }],
  },
};

describe('Unified views overview page', () => {
  let harness: RouterTestingHarness;
  const page = () =>
    (harness.routeNativeElement as HTMLElement).querySelector(
      'app-unified-views-page',
    ) as HTMLElement;
  const rows = () => [
    ...page().querySelectorAll<HTMLTableRowElement>('app-unified-views-table tbody tr'),
  ];
  const names = () => rows().map((r) => r.querySelector('td a')?.textContent?.trim());

  const http = () => TestBed.inject(HttpTestingController);
  const tick = () => new Promise((resolve) => setTimeout(resolve));

  /** Opens the page and answers its GET /api/v1/unified-views; returns the request's URL with params. */
  async function open(url: string, list: UnifiedViewList = LIST): Promise<string> {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(undefined, { unifiedViews: 'backend' }),
      ],
    });
    harness = await RouterTestingHarness.create(url);
    return answer(list);
  }

  async function answer(list: UnifiedViewList = LIST): Promise<string> {
    for (let i = 0; i < 50; i++) {
      const found = http().match((r) => r.url.endsWith('/api/v1/unified-views'));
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
    throw new Error('no request to /api/v1/unified-views');
  }

  it('lists the Unified views from the API with members, Connectors, distinct Observables, overlap and author', async () => {
    const sent = await open('/unified-views');
    expect(sent).toBe('/api/v1/unified-views?pageSize=200');
    const headers = [...page().querySelectorAll('thead th')].map((th) => th.textContent?.trim());
    expect(headers).toEqual([
      'Name',
      'Queries',
      'Connectors',
      'Distinct Observables',
      'Overlap',
      'Author',
      'Last updated',
    ]);
    expect(names()).toEqual(['Modbus everywhere', 'OT in NL']);
    const ot = rows()[1];
    const cells = [...ot.querySelectorAll('td')].map((td) =>
      td.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(cells[1]).toContain('2');
    expect(ot.textContent).toContain('1 paused');
    expect(cells[3]).toBe('1,234');
    expect(cells[4]).toBe('25%');
    // A view without counts (e.g. no Observables read yet) shows a dash.
    expect(rows()[0].querySelectorAll('td')[3].textContent?.trim()).toBe('—');
    expect(cells[5]).toBe('AA Ana Analyst');
    // A long name is cut off to the column width, with the full name on hover.
    const link = ot.querySelector('a[title="OT in NL"]');
    expect(link?.classList).toContain('truncate');
  });

  it('de-duplicates Observables: distinct count is below the sum of member Observables when they overlap', () => {
    const detail = getMockUnifiedViewDetail('v-danfoss-nl');
    expect(detail?.queries.map((q) => q.id)).toEqual(['q-danfoss-shodan', 'q-danfoss-censys']);
    const shared = detail?.observables.filter((i) => i.connectors.length > 1) ?? [];
    expect(shared.length).toBeGreaterThan(0);
    expect(shared[0].connectors).toEqual(['shodan', 'censys']);
    const observables = detail?.observables ?? [];
    expect(new Set(observables.map((i) => `${i.type}|${i.value.toLowerCase()}`)).size).toBe(
      observables.length,
    );
    expect(observables.every((i) => new Set(i.queryIds).size === i.queryIds.length)).toBe(true);
    expect(observables.length).toBeLessThan(48 * 2);
    expect(overlapPct(detail?.observables ?? [])).toBe(
      Math.round((shared.length / (detail?.observables.length ?? 1)) * 100),
    );
  });

  it('sends Connector, Author and search from the URL to the API, and says when nothing matches', async () => {
    const sent = await open('/unified-views?connector=censys&author=a1&q=modbus', {
      ...LIST,
      items: [],
      total: 0,
    });
    const params = new URL(sent, 'http://x').searchParams;
    expect([params.get('connector'), params.get('author'), params.get('q')]).toEqual([
      'censys',
      'a1',
      'modbus',
    ]);
    expect(rows()[0].textContent).toContain('No Unified views match these filters.');
    expect(page().querySelector('#views-title + p')?.textContent?.trim()).toBe(
      '0 Unified views match',
    );
  });

  it('invites to create the first one when there are none', async () => {
    await open('/unified-views', { ...LIST, items: [], total: 0 });
    const empty = rows()[0];
    expect(empty.textContent).toContain('No Unified views yet.');
    expect(empty.querySelector('a')?.getAttribute('href')).toBe('/unified-views/new');
  });

  it('opens a view from a row', async () => {
    await open('/unified-views');
    rows()[1].querySelectorAll('td')[1].click();
    const router = TestBed.inject(Router);
    for (let i = 0; i < 50 && !router.url.includes(OT_VIEW.id); i++) {
      await tick();
    }
    expect(router.url).toContain(`/unified-views/${OT_VIEW.id}`);
  });

  it('has two header buttons (Filters, New Unified view) and a short count', async () => {
    await open('/unified-views');
    const header = page().querySelector('[hlmCardHeader]') as HTMLElement;
    expect([...header.querySelectorAll('button, a')].map((el) => el.textContent?.trim())).toEqual([
      'Filters',
      'New Unified view',
    ]);
    expect(header.querySelector('a')?.getAttribute('href')).toBe('/unified-views/new');
    expect(page().querySelector('#views-title + p')?.textContent?.trim()).toBe('2 Unified views');
  });
});
