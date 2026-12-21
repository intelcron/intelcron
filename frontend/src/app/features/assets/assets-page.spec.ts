import { HttpTestingController, type TestRequest } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { Asset, AssetList } from '../../data-access/assets-api';
import { provideSignedIn, TEST_USER } from '../../testing/auth';
import { importSummary, MATCHING_POLL_MS } from './assets-page';

const ANA = { id: '019c1d6e-0000-7000-8000-0000000000a1', displayName: 'Ana Analyst' };

const RANGE: Asset = {
  id: '019c1d6e-0000-7000-8000-0000000000f1',
  type: 'ip-range',
  value: '62.45.0.0-62.45.255.255',
  organization: 'Acme, Inc.',
  description: 'Office range',
  labels: ['NL'],
  silenced: false,
  matches: 1234,
  createdBy: ANA,
  createdAt: '2026-12-18T09:00:00Z',
  updatedBy: ANA,
  updatedAt: '2026-12-18T09:00:00Z',
};
const DOMAIN: Asset = {
  ...RANGE,
  id: '019c1d6e-0000-7000-8000-0000000000f2',
  type: 'domain',
  value: 'mail.acme.example',
  description: '',
  labels: [],
  silenced: true,
  matches: 0,
};

function page(items: Asset[], matchingPending = false): AssetList {
  return {
    items,
    matchingPending,
    page: 1,
    pageSize: 50,
    total: items.length,
    facets: {
      types: [
        { value: 'domain', label: 'Domain', count: 1 },
        { value: 'ip-range', label: 'IP range', count: 1 },
      ],
      organizations: [{ value: 'Acme, Inc.', label: 'Acme, Inc.', count: 2 }],
      labels: [{ value: 'NL', label: 'NL', count: 1 }],
      silenced: [
        { value: 'false', label: 'Not silenced', count: 1 },
        { value: 'true', label: 'Silenced', count: 1 },
      ],
    },
  };
}

describe('Assets page', () => {
  let harness: RouterTestingHarness;
  const el = () => harness.routeNativeElement as HTMLElement;
  const http = () => TestBed.inject(HttpTestingController);
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  const settle = async () => {
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
  };
  async function next(method: string, path: string): Promise<TestRequest> {
    for (let i = 0; i < 50; i++) {
      const found = http().match((r) => r.method === method && r.url.endsWith(path));
      if (found.length) {
        return found[0];
      }
      await tick();
    }
    throw new Error(`no ${method} ${path}`);
  }
  const button = (text: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === text || b.getAttribute('aria-label') === text,
    );
  const dialogButton = (text: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('hlm-dialog-content button')].find(
      (b) => b.textContent?.trim() === text,
    );
  const setValue = async (id: string, value: string) => {
    const input = document.getElementById(id) as HTMLInputElement;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    await settle();
  };

  async function open(
    role: 'admin' | 'analyst' | 'viewer',
    url = '/assets',
    items = [RANGE, DOMAIN],
  ) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role }),
      ],
    });
    harness = await RouterTestingHarness.create(url);
    const req = await next('GET', '/api/v1/assets');
    req.flush(page(items));
    await settle();
    return req;
  }

  it('lists Assets with type, organization, Labels and silenced; Viewers get no actions', async () => {
    await open('viewer');
    const rows = [...el().querySelectorAll('tbody tr')].map((r) =>
      r.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(rows[0]).toContain('62.45.0.0-62.45.255.255');
    expect(rows[0]).toContain('IP range');
    expect(rows[0]).toContain('Acme, Inc.');
    expect(rows[0]).toContain('NL');
    expect(rows[0]).toContain('by Ana Analyst');
    expect(rows[0]).toContain('1,234');
    expect(rows[1]).toContain('Silenced');
    expect(el().querySelector('thead')?.textContent).toContain('Matching Observables');
    expect(el().querySelector('[role="status"]')).toBeNull();
    expect(button('Add Asset')).toBeUndefined();
    expect(button('Edit 62.45.0.0-62.45.255.255')).toBeUndefined();
    expect(el().querySelector('hlm-checkbox')).toBeNull();
  });

  it('says when a rescan is pending and reads the list again until it is done', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'], shouldAdvanceTime: true });
    try {
      TestBed.configureTestingModule({
        providers: [
          provideRouter(routes, ...routerFeatures),
          ...provideSignedIn({ ...TEST_USER, role: 'analyst' }),
        ],
      });
      harness = await RouterTestingHarness.create('/assets');
      (await next('GET', '/api/v1/assets')).flush(page([RANGE], true));
      await settle();
      expect(el().querySelector('[role="status"]')?.textContent).toContain(
        'Matching Observables against the latest Asset changes',
      );
      expect(http().match((r) => r.url.endsWith('/api/v1/assets'))).toHaveLength(0);
      await vi.advanceTimersByTimeAsync(MATCHING_POLL_MS);
      (await next('GET', '/api/v1/assets')).flush(page([{ ...RANGE, matches: 7 }]));
      await settle();
      expect(el().querySelector('[role="status"]')).toBeNull();
      expect(el().querySelector('tbody td.tabular-nums')?.textContent?.trim()).toBe('7');
      await vi.advanceTimersByTimeAsync(MATCHING_POLL_MS * 2);
      expect(http().match((r) => r.url.endsWith('/api/v1/assets'))).toHaveLength(0);
    } finally {
      vi.useRealTimers();
    }
  });

  it('sends the URL filters to the API, an organization with a comma as one value', async () => {
    const req = await open(
      'viewer',
      '/assets?organization=Acme%252C%2520Inc.&silenced=false&type=ip-range&q=62.45.10.10&sort=organization.desc',
    );
    expect(req.request.params.getAll('organization')).toEqual(['Acme, Inc.']);
    expect(req.request.params.get('silenced')).toBe('false');
    expect(req.request.params.get('type')).toBe('ip-range');
    expect(req.request.params.get('q')).toBe('62.45.10.10');
    expect(req.request.params.get('sort')).toBe('organization.desc');
  });

  it('adds an IP range from a start and an end address, and shows a server error at its field', async () => {
    await open('analyst');
    button('Add Asset')?.click();
    await settle();
    (
      [...document.querySelectorAll<HTMLButtonElement>('hlm-dialog-content button')].find(
        (b) => b.textContent?.trim() === 'IP range',
      ) as HTMLButtonElement
    ).click();
    await settle();
    await setValue('asset-start', '192.0.2.9');
    await setValue('asset-end', '192.0.2.1');
    await setValue('asset-organization', 'Acme, Inc.');
    dialogButton('Add Asset')?.click();
    await settle();
    const post = await next('POST', '/api/v1/assets');
    expect(post.request.body).toEqual({
      type: 'ip-range',
      value: '192.0.2.9-192.0.2.1',
      organization: 'Acme, Inc.',
      description: '',
      labels: [],
      silenced: false,
    });
    post.flush(
      {
        type: 'about:blank',
        title: 'Bad Request',
        status: 400,
        detail: 'The start of a range is not after its end.',
        errors: [{ pointer: '/value', detail: 'The start of a range is not after its end.' }],
      },
      { status: 400, statusText: 'Bad Request' },
    );
    await settle();
    expect(document.getElementById('asset-value-hint')?.textContent).toContain(
      'The start of a range is not after its end.',
    );
  });

  it('asks for the organization before saving', async () => {
    await open('admin');
    button('Add Asset')?.click();
    await settle();
    await setValue('asset-value', '192.0.2.10');
    dialogButton('Add Asset')?.click();
    await settle();
    expect(document.getElementById('asset-organization-hint')?.textContent).toContain(
      'Enter the organization',
    );
    expect(http().match((r) => r.method === 'POST')).toEqual([]);
  });

  it('silences the selected Assets together', async () => {
    await open('analyst');
    const boxes = el().querySelectorAll<HTMLElement>('tbody hlm-checkbox button');
    boxes[0].click();
    boxes[1].click();
    await settle();
    expect(el().textContent).toContain('2 selected');
    button('Silence')?.click();
    const post = await next('POST', '/api/v1/assets/bulk');
    expect(post.request.body).toEqual({ action: 'silence', ids: [RANGE.id, DOMAIN.id] });
    post.flush({ affected: 1 });
    (await next('GET', '/api/v1/assets')).flush(page([RANGE, DOMAIN]));
    await settle();
    expect(el().textContent).not.toContain('2 selected');
  });

  it('deletes one Asset after confirming', async () => {
    await open('admin');
    button('Delete 62.45.0.0-62.45.255.255')?.click();
    await settle();
    expect(document.querySelector('hlm-dialog-content')?.textContent).toContain(
      'Delete 62.45.0.0-62.45.255.255?',
    );
    dialogButton('Delete Asset')?.click();
    const del = await next('DELETE', `/api/v1/assets/${RANGE.id}`);
    del.flush(null, { status: 204, statusText: 'No Content' });
    (await next('GET', '/api/v1/assets')).flush(page([DOMAIN]));
    await settle();
    expect(el().textContent).not.toContain('62.45.0.0-62.45.255.255');
  });

  const pickFile = async (text: string) => {
    const input = document.getElementById('assets-file') as HTMLInputElement;
    const file = new File([text], 'assets.csv', { type: 'text/csv' });
    Object.defineProperty(input, 'files', {
      configurable: true,
      value: { 0: file, length: 1, item: (i: number) => (i === 0 ? file : null) },
    });
    input.dispatchEvent(new Event('change'));
    await settle();
  };

  it('uploads a CSV and lists the lines of a refused file', async () => {
    await open('analyst');
    button('Upload CSV')?.click();
    await settle();
    expect(dialogButton('Upload')?.disabled).toBe(true);
    await pickFile('type,value,organization\nip,192.0.2.1,Acme\nhost,x,Acme\n');
    dialogButton('Upload')?.click();
    const refused = await next('POST', '/api/v1/assets/import');
    expect(refused.request.body).toBe('type,value,organization\nip,192.0.2.1,Acme\nhost,x,Acme\n');
    refused.flush(
      {
        type: 'about:blank',
        title: 'Bad Request',
        status: 400,
        detail: '1 row is not valid; nothing was imported.',
        errors: [{ pointer: '/rows/3/type', detail: 'Choose ip, ip-range or domain.' }],
      },
      { status: 400, statusText: 'Bad Request' },
    );
    await settle();
    const alert = document.querySelector('hlm-dialog-content [role="alert"]')?.textContent ?? '';
    expect(alert).toContain('nothing was imported');
    expect(alert.replace(/\s+/g, ' ')).toContain('Line 3, type: Choose ip, ip-range or domain.');

    dialogButton('Upload')?.click();
    (await next('POST', '/api/v1/assets/import')).flush({ created: 2, updated: 1, unchanged: 0 });
    (await next('GET', '/api/v1/assets')).flush(page([RANGE]));
    await settle();
    expect(document.querySelector('hlm-dialog-content')).toBeNull();
  });

  it('exports the listed Assets with the URL filters; Viewers may export but not upload', async () => {
    await open('viewer', '/assets?type=domain&sort=organization.desc');
    expect(button('Upload CSV')).toBeUndefined();
    button('Export CSV')?.click();
    const req = await next('GET', '/api/v1/assets/export');
    expect(req.request.params.get('type')).toBe('domain');
    expect(req.request.params.get('sort')).toBe('organization.desc');
    expect(req.request.params.has('page')).toBe(false);
  });

  it('sums up an upload with only what happened', () => {
    expect(importSummary({ created: 3, updated: 0, unchanged: 0 })).toBe('Added 3 Assets.');
    expect(importSummary({ created: 2, updated: 1, unchanged: 4 })).toBe(
      'Added 2 Assets, updated 1 Asset; 4 unchanged.',
    );
    expect(importSummary({ created: 0, updated: 0, unchanged: 1 })).toBe(
      'Nothing changed: 1 Asset already as in the file.',
    );
  });
});
