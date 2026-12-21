import { TestBed } from '@angular/core/testing';
import { HttpTestingController } from '@angular/common/http/testing';
import { Location } from '@angular/common';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { OrgObservableList } from '../../data-access/org-observables-api';
import { provideSignedIn } from '../../testing/auth';
import { mockOrgObservables } from '../../mock/org-observables';
import { getMockUnifiedViewDetail } from '../../mock/unified-view';
import { filterOrgObservables, foundInBucket, lastSeenBucket } from './observable-filters';

const none = { search: '', types: [], connectors: [], found: [], seen: [], labels: [] };

describe('Organization Observable index (mock)', () => {
  it('lists each Observable once by type + value, across all Queries', () => {
    const observables = mockOrgObservables();
    expect(new Set(observables.map((i) => i.key)).size).toBe(observables.length);
    expect(
      observables.every(
        (i) => new Set(i.sightings.map((s) => s.query.id)).size === i.sightings.length,
      ),
    ).toBe(true);
  });

  it('counts overlap from the Unified views (found by several Queries)', () => {
    const shared = getMockUnifiedViewDetail('v-danfoss-nl')?.observables.find(
      (i) => i.queryIds.length > 1,
    );
    if (!shared) throw new Error('expected shared Observable');
    const org = mockOrgObservables().find(
      (i) => i.value === shared.value && i.type === shared.type,
    );
    expect(org?.sightings.map((s) => s.query.id)).toEqual(
      expect.arrayContaining(['q-danfoss-shodan', 'q-danfoss-censys']),
    );
    expect(org?.views.map((v) => v.id)).toContain('v-danfoss-nl');
  });

  it('filters by type, found-in and last-observed buckets', () => {
    const observables = mockOrgObservables();
    const ports = filterOrgObservables(observables, { ...none, types: ['port'] });
    expect(ports.length).toBeGreaterThan(0);
    expect(ports.every((i) => i.type === 'port')).toBe(true);
    const multi = filterOrgObservables(observables, { ...none, found: ['4+'] });
    expect(multi.every((i) => i.sightings.length >= 4 && foundInBucket(i) === '4+')).toBe(true);
    const recent = filterOrgObservables(observables, { ...none, seen: ['24h'] });
    expect(recent.every((i) => lastSeenBucket(i) === '24h')).toBe(true);
    expect(
      filterOrgObservables(observables, { ...none, search: 'TRANSIP' }).every((i) =>
        i.value.includes('TransIP'),
      ),
    ).toBe(true);
  });
});

const PAGE: OrgObservableList = {
  items: [
    {
      type: 'ip',
      value: '198.51.100.7',
      queries: 2,
      firstSeen: '2026-11-25T06:00:00Z',
      lastSeen: '2026-11-27T06:00:00Z',
      falsePositive: false,
      matchesAsset: false,
    },
    {
      type: 'port',
      value: '102/tcp',
      queries: 1,
      firstSeen: '2026-11-25T06:00:00Z',
      lastSeen: '2026-11-26T06:00:00Z',
      falsePositive: false,
      matchesAsset: false,
    },
  ],
  page: 1,
  pageSize: 50,
  total: 2,
  falsePositives: 0,
  assetMatches: 0,
  facets: {
    types: [
      { value: 'ip', label: 'IP', count: 120 },
      { value: 'port', label: 'Port/service', count: 3 },
    ],
    connectors: [{ value: 'shodan', label: 'Shodan', count: 123 }],
    found: [
      { value: '1', label: '1 Query', count: 122 },
      { value: '2-3', label: '2–3 Queries', count: 1 },
    ],
    lastSeen: [{ value: '24h', label: 'Last 24 hours', count: 123 }],
    labels: [{ value: 'NL', label: 'NL', count: 123 }],
  },
};

describe('Observables overview page', () => {
  let harness: RouterTestingHarness;
  const root = () => harness.routeNativeElement as HTMLElement;
  const http = () => TestBed.inject(HttpTestingController);
  const tick = () => new Promise((resolve) => setTimeout(resolve));

  /** Waits for a request whose URL (with params) contains `part`. */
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

  async function open(url: string, page: OrgObservableList = PAGE): Promise<string> {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(undefined, { orgObservables: 'backend' }),
      ],
    });
    harness = await RouterTestingHarness.create(url);
    const req = await next('/api/v1/observables');
    const sent = req.request.urlWithParams;
    req.flush(page);
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
    return sent;
  }

  it('lists the Observables from the API with Type, Queries, First seen and Last observed', async () => {
    const sent = await open('/observables');
    expect(sent).toBe('/api/v1/observables?page=1&pageSize=50');
    expect(root().querySelector('[hlmCardDescription]')?.textContent?.trim()).toBe(
      '123 Observables',
    );
    const rows = [...root().querySelectorAll('tbody tr')].map((tr) =>
      [...tr.querySelectorAll('td')].slice(0, 3).map((td) => td.textContent?.trim()),
    );
    expect(rows).toEqual([
      ['198.51.100.7', 'IP', '2'],
      ['102/tcp', 'Port/service', '1'],
    ]);
  });

  it('sends the filters, sort and page from the URL (seen → lastSeen)', async () => {
    const sent = await open(
      '/observables?type=ip&connector=shodan&found=2-3&seen=24h&label=NL&q=198&sort=queries.desc&page=2',
    );
    expect(sent).toBe(
      '/api/v1/observables?type=ip&connector=shodan&found=2-3&lastSeen=24h&label=NL&q=198&sort=queries.desc&page=2&pageSize=50',
    );
    expect(root().querySelector('[hlmCardDescription]')?.textContent?.trim()).toBe(
      '2 of 123 Observables',
    );
  });

  it('exports the CSV with the same search, filters and sort, without the page', async () => {
    Object.assign(URL, { createObjectURL: vi.fn(() => 'blob:csv'), revokeObjectURL: vi.fn() });
    const names: string[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      names.push(this.download);
    });
    await open('/observables?type=ip&connector=shodan&seen=24h&q=198&sort=queries.desc&page=2');
    const button = root().querySelector<HTMLButtonElement>('ui-export-button button');
    expect(button?.textContent?.trim()).toBe('Export CSV');
    button?.click();
    const req = await next('/api/v1/observables/export');
    expect(req.request.urlWithParams).toBe(
      '/api/v1/observables/export?type=ip&connector=shodan&lastSeen=24h&q=198&sort=queries.desc',
    );
    harness.fixture.detectChanges();
    expect(button?.getAttribute('aria-busy')).toBe('true');
    req.flush('Observable value\n', {
      headers: {
        'Content-Disposition': 'attachment; filename="intelcron-observables-20261203-1015.csv"',
      },
    });
    for (let i = 0; i < 5; i++) {
      await tick();
    }
    expect(names).toEqual(['intelcron-observables-20261203-1015.csv']);
    click.mockRestore();
  });

  it('sends a search with its one type, and no type without a search', async () => {
    expect(await open('/observables?type=ip,domain&connector=shodan')).toBe(
      '/api/v1/observables?connector=shodan&page=1&pageSize=50',
    );
  });

  it('searches in IP when the URL has no valid type', async () => {
    expect(await open('/observables?q=198')).toBe(
      '/api/v1/observables?type=ip&q=198&page=1&pageSize=50',
    );
  });

  describe('search bar', () => {
    const input = () => root().querySelector<HTMLInputElement>('input[type="search"]');
    const typeIn = (text: string) => {
      const i = input();
      if (!i) throw new Error('no search input');
      i.value = text;
      i.dispatchEvent(new Event('input'));
    };
    const url = () => TestBed.inject(Router).url;
    async function urlContains(part: string) {
      for (let i = 0; i < 50 && !url().includes(part); i++) {
        await tick();
      }
      expect(url()).toContain(part);
    }

    it('is always visible above the results, with IP chosen by default', async () => {
      await open('/observables');
      const bar = root().querySelector('ui-search-bar');
      expect(bar).not.toBeNull();
      expect(bar?.compareDocumentPosition(root().querySelector('table') as Node)).toBe(
        Node.DOCUMENT_POSITION_FOLLOWING,
      );
      expect(bar?.querySelector('hlm-select-trigger')?.textContent).toContain('IP');
      expect(input()?.placeholder).toContain('198.51.100.7');
    });

    it('does not search while typing', async () => {
      await open('/observables');
      typeIn('198.51');
      for (let i = 0; i < 5; i++) {
        await tick();
      }
      expect(http().match((r) => r.urlWithParams.includes('q='))).toEqual([]);
      expect(url()).not.toContain('q=');
    });

    it('searches on the Search button, with the type, and puts it in the URL', async () => {
      await open('/observables?page=3');
      typeIn('198.51');
      root().querySelector<HTMLButtonElement>('ui-search-bar button[type="submit"]')?.click();
      await urlContains('q=198.51');
      // IP is the default type, so the URL leaves it out; the page goes back to 1.
      expect(url()).toBe('/observables?q=198.51');
      const req = await next('q=198.51');
      expect(req.request.urlWithParams).toBe(
        '/api/v1/observables?type=ip&q=198.51&page=1&pageSize=50',
      );
      req.flush(PAGE);
    });

    it('searches on Enter (form submit)', async () => {
      await open('/observables');
      typeIn('example');
      root()
        .querySelector('ui-search-bar form')
        ?.dispatchEvent(new Event('submit', { cancelable: true }));
      await urlContains('q=example');
      (await next('q=example')).flush(PAGE);
    });

    it('shows the unfiltered list again when the search is cleared', async () => {
      await open('/observables?type=domain&q=plc');
      expect(input()?.value).toBe('plc');
      typeIn('');
      root().querySelector<HTMLButtonElement>('ui-search-bar button[type="submit"]')?.click();
      for (let i = 0; i < 50 && url().includes('q='); i++) {
        await tick();
      }
      expect(url()).toBe('/observables');
      const req = await next('/api/v1/observables?page=1');
      expect(req.request.urlWithParams).toBe('/api/v1/observables?page=1&pageSize=50');
      req.flush(PAGE);
    });
  });

  it('has no Search or Type in the filter dialog', async () => {
    await open('/observables');
    root().querySelector<HTMLButtonElement>('ui-filter-dialog button')?.click();
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
    const dialog = document.querySelector('hlm-dialog-content');
    expect(dialog).not.toBeNull();
    const text = dialog?.textContent ?? '';
    expect(dialog?.querySelector('input[type="search"]')).toBeNull();
    expect(text).not.toContain('Search');
    expect(
      [...(dialog?.querySelectorAll('legend') ?? [])].map((l) => l.textContent?.trim()),
    ).not.toContain('Type');
    expect(text).toContain('Connector');
  });

  it('falls back to the defaults for invalid or unknown values in the URL, without errors', async () => {
    const sent = await open(
      '/observables?connector=shodan,bogus&found=9&seen=24h&fp=maybe&sort=evil.desc&page=abc&type=nope&q=198',
    );
    expect(sent).toBe(
      '/api/v1/observables?type=ip&connector=shodan&lastSeen=24h&q=198&page=1&pageSize=50',
    );
  });

  it('shows the last page when the URL asks for an empty page past the end', async () => {
    await open('/observables?page=9', { ...PAGE, items: [], page: 9, total: 60 });
    const req = await next('page=2');
    expect(req.request.urlWithParams).toBe('/api/v1/observables?page=2&pageSize=50');
    req.flush({ ...PAGE, page: 2, total: 60 });
    expect(TestBed.inject(Router).url).toBe('/observables?page=2');
  });

  it('adds a history entry for a page change, and replaces it for filters and sort', async () => {
    await open('/observables', { ...PAGE, total: 120 });
    const location = TestBed.inject(Location);
    const settle = async (part: string) => {
      (await next(part)).flush({ ...PAGE, total: 120 });
      for (let i = 0; i < 5; i++) {
        await tick();
        harness.fixture.detectChanges();
      }
    };
    [...root().querySelectorAll<HTMLButtonElement>('nav[aria-label="Observable pages"] button')]
      .find((b) => b.textContent?.trim() === 'Next')
      ?.click();
    await settle('page=2');
    expect(location.path()).toBe('/observables?page=2');
    const header = [...root().querySelectorAll<HTMLButtonElement>('thead button')].find(
      (b) => b.textContent?.trim() === 'Queries',
    );
    header?.click();
    await settle('sort=queries.desc');
    // Sorting replaced the page-2 entry and went back to page 1.
    expect(location.path()).toBe('/observables?sort=queries.desc');
    location.back();
    for (let i = 0; i < 5; i++) {
      await tick();
    }
    expect(location.path()).toBe('/observables');
  });

  it('sorts through the URL', async () => {
    await open('/observables');
    const header = [...root().querySelectorAll<HTMLButtonElement>('thead button')].find(
      (b) => b.textContent?.trim() === 'Queries',
    );
    header?.click();
    for (let i = 0; i < 50 && !TestBed.inject(Router).url.includes('sort='); i++) {
      await tick();
    }
    expect(TestBed.inject(Router).url).toContain('sort=queries.desc');
    (await next('sort=queries.desc')).flush(PAGE);
  });

  it('opens a side panel with the Queries that found the Observable', async () => {
    await open('/observables');
    root().querySelector<HTMLButtonElement>('tbody tr button')?.click();
    const req = await next('/api/v1/observable-sightings');
    expect(req.request.urlWithParams).toBe(
      '/api/v1/observable-sightings?type=ip&value=198.51.100.7',
    );
    req.flush({
      type: 'ip',
      value: '198.51.100.7',
      firstSeen: '2026-11-25T06:00:00Z',
      lastSeen: '2026-11-27T06:00:00Z',
      queries: [
        {
          id: '019c1d6e-0000-7000-8000-0000000000b1',
          name: 'S7comm on port 102 (NL)',
          connector: 'shodan',
          firstSeen: '2026-11-25T06:00:00Z',
          lastSeen: '2026-11-27T06:00:00Z',
          timesSeen: 3,
          deleted: false,
        },
        {
          id: '019c1d6e-0000-7000-8000-0000000000b2',
          name: 'Exposed PLCs',
          connector: 'censys',
          firstSeen: '2026-11-26T06:00:00Z',
          lastSeen: '2026-11-26T06:00:00Z',
          timesSeen: 1,
          deleted: false,
        },
      ],
      platformLinks: [
        { connector: 'shodan', url: 'https://www.shodan.io/host/198.51.100.7' },
        { connector: 'virustotal', url: 'https://www.virustotal.com/gui/ip-address/198.51.100.7' },
      ],
    });
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
    const sheet =
      document.querySelector('hlm-sheet-content')?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(sheet).toContain('198.51.100.7');
    // One link per platform the API gives, in its own section (not on the Queries); each opens in a new tab.
    const section = document.querySelector('[aria-labelledby="observable-platforms-title"]');
    expect(section?.querySelector('h4')?.textContent?.trim()).toBe('Open in');
    const links = [...document.querySelectorAll<HTMLAnchorElement>('[data-platform-link]')];
    expect(links.every((a) => section?.contains(a))).toBe(true);
    expect(links.map((a) => a.href)).toEqual([
      'https://www.shodan.io/host/198.51.100.7',
      'https://www.virustotal.com/gui/ip-address/198.51.100.7',
    ]);
    expect(links.every((a) => a.target === '_blank' && a.rel === 'noopener noreferrer')).toBe(true);
    expect(links.map((a) => a.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
      'Shodan (opens in a new tab)',
      'VirusTotal (opens in a new tab)',
    ]);
    // Counted from the sightings (Organization-wide), so the same in every list that opens it.
    expect(sheet).toContain('Found by 2 Queries');
    expect(sheet).toContain('S7comm on port 102 (NL)');
    expect(sheet).toContain('seen in 3 Runs');
  });

  it('says how many False positives are hidden and shows them on request', async () => {
    await open('/observables', { ...PAGE, falsePositives: 4 });
    const desc = root().querySelector('[hlmCardDescription]');
    expect(desc?.textContent?.replace(/\s+/g, ' ')).toContain('4 false positives hidden');
    [...(desc?.querySelectorAll('button') ?? [])]
      .find((b) => b.textContent?.trim() === 'Show')
      ?.click();
    for (let i = 0; i < 50 && !TestBed.inject(Router).url.includes('fp=include'); i++) {
      await tick();
    }
    expect(TestBed.inject(Router).url).toContain('fp=include');
    (await next('fp=include')).flush(PAGE);
  });

  it('sends the False positive filter from the URL and mutes marked rows with a badge', async () => {
    const sent = await open('/observables?fp=only', {
      ...PAGE,
      items: [{ ...PAGE.items[0], falsePositive: true }],
      total: 1,
      falsePositives: 1,
      assetMatches: 0,
    });
    expect(sent).toBe('/api/v1/observables?fp=only&page=1&pageSize=50');
    const row = root().querySelector('tbody tr');
    expect(row?.hasAttribute('data-false-positive')).toBe(true);
    expect(row?.textContent).toContain('False positive');
    expect(root().querySelector('[hlmCardDescription]')?.textContent).not.toContain('hidden');
  });

  it('shows the Organization mark and per-Query marks in the side panel', async () => {
    await open('/observables?fp=include');
    root().querySelector<HTMLButtonElement>('tbody tr button')?.click();
    const by = { id: '019c1d6e-0000-7000-8000-0000000000a1', displayName: 'Ada Analyst' };
    (await next('/api/v1/observable-sightings')).flush({
      type: 'ip',
      value: '198.51.100.7',
      firstSeen: '2026-11-25T06:00:00Z',
      lastSeen: '2026-11-27T06:00:00Z',
      falsePositive: {
        scope: 'org',
        reason: 'honeypot',
        note: 'Known scanner farm',
        by,
        at: '2026-11-27T08:00:00Z',
      },
      queries: [
        {
          id: '019c1d6e-0000-7000-8000-0000000000b1',
          name: 'S7comm on port 102 (NL)',
          connector: 'shodan',
          firstSeen: '2026-11-25T06:00:00Z',
          lastSeen: '2026-11-27T06:00:00Z',
          timesSeen: 3,
          deleted: false,
          falsePositive: { scope: 'query', reason: 'cdn', by, at: '2026-11-26T08:00:00Z' },
        },
      ],
      platformLinks: [],
    });
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
    const sheet =
      document.querySelector('hlm-sheet-content')?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(sheet).toContain('False positive for all Queries');
    expect(sheet).toContain('Known scanner farm');
    expect(sheet).toContain('by Ada Analyst');
    expect(sheet).toMatch(/False positive\s*CDN \/ shared hosting · by Ada Analyst/);
    // No enabled platform has a page for it: no Open in section.
    expect(document.querySelector('[aria-labelledby="observable-platforms-title"]')).toBeNull();
  });

  it('lists a deleted Query faded, without a link', async () => {
    await open('/observables');
    root().querySelector<HTMLButtonElement>('tbody tr button')?.click();
    (await next('/api/v1/observable-sightings')).flush({
      type: 'ip',
      value: '198.51.100.7',
      firstSeen: '2026-11-25T06:00:00Z',
      lastSeen: '2026-11-27T06:00:00Z',
      queries: [
        {
          id: '019c1d6e-0000-7000-8000-0000000000b1',
          name: 'S7comm on port 102 (NL)',
          connector: 'shodan',
          firstSeen: '2026-11-25T06:00:00Z',
          lastSeen: '2026-11-27T06:00:00Z',
          timesSeen: 3,
          deleted: false,
        },
        {
          id: '019c1d6e-0000-7000-8000-0000000000b2',
          name: 'Old Danfoss Query',
          connector: 'censys',
          firstSeen: '2026-11-20T06:00:00Z',
          lastSeen: '2026-11-21T06:00:00Z',
          timesSeen: 1,
          deleted: true,
        },
      ],
    });
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
    const sheet = document.querySelector('hlm-sheet-content');
    const gone = sheet?.querySelector('li[data-deleted]');
    expect(gone?.textContent).toContain('Old Danfoss Query');
    expect(gone?.textContent).toContain('Deleted');
    expect(gone?.querySelector('a')).toBeNull();
    expect(sheet?.querySelector('a[href$="0000000000b1"]')).not.toBeNull();
    // Its Connector no longer counts for the Observable.
    expect(sheet?.querySelector('dl')?.textContent).not.toContain('Censys');
  });

  it('sends the Matches an Asset filter from the URL and shows the Asset badge', async () => {
    const sent = await open('/observables?asset=match', {
      ...PAGE,
      items: [{ ...PAGE.items[0], matchesAsset: true }],
      total: 1,
      assetMatches: 1,
    });
    expect(sent).toBe('/api/v1/observables?asset=match&page=1&pageSize=50');
    const badges = [...root().querySelectorAll('tbody tr [hlmBadge]')].map((b) =>
      b.textContent?.trim(),
    );
    expect(badges).toContain('Asset');
    expect(root().querySelector('[hlmCardDescription]')?.textContent).toContain('1 of 123');
  });

  it('shows no Asset badge on an Observable that matches none', async () => {
    await open('/observables');
    const badges = [...root().querySelectorAll('tbody tr [hlmBadge]')].map((b) =>
      b.textContent?.trim(),
    );
    expect(badges).not.toContain('Asset');
  });

  it('lists the matching Assets in the side panel, IPs first, a silenced one marked', async () => {
    await open('/observables');
    root().querySelector<HTMLButtonElement>('tbody tr button')?.click();
    (await next('/api/v1/observable-sightings')).flush({
      type: 'ip',
      value: '198.51.100.7',
      firstSeen: '2026-11-25T06:00:00Z',
      lastSeen: '2026-11-27T06:00:00Z',
      queries: [],
      platformLinks: [],
      assets: [
        {
          id: '019c1d6e-0000-7000-8000-0000000000c1',
          type: 'ip',
          value: '198.51.100.7',
          organization: 'Acme NL',
          silenced: true,
        },
        {
          id: '019c1d6e-0000-7000-8000-0000000000c2',
          type: 'ip-range',
          value: '198.51.100.0-198.51.100.255',
          organization: 'Acme',
          silenced: false,
        },
      ],
    });
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
    const items = [...document.querySelectorAll('[data-matching-asset]')].map((li) =>
      [...li.querySelectorAll('span, p')].map((e) => e.textContent?.trim()).join(' | '),
    );
    expect(document.querySelector('#observable-assets-title')?.textContent).toBe('Matching Assets');
    expect(items).toEqual([
      '198.51.100.7 | IP | Silenced | Acme NL',
      '198.51.100.0-198.51.100.255 | IP range | Acme',
    ]);
  });
});
