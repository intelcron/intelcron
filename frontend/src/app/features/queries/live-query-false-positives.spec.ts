import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { QueryObservableList } from '../../data-access/query-observables-api';
import { provideSignedIn, TEST_USER } from '../../testing/auth';
import { S7_QUERY } from '../../testing/queries';

const IP = {
  type: 'ip' as const,
  value: '198.51.100.7',
  firstSeen: '2026-11-25T06:00:00Z',
  lastSeen: '2026-11-27T06:00:00Z',
  timesSeen: 2,
  matchesAsset: false,
};
const MARKED = {
  ...IP,
  value: '198.51.100.8',
  falsePositive: {
    scope: 'org' as const,
    reason: 'honeypot' as const,
    note: 'Our scanner',
    by: { id: '019c1d6e-0000-7000-8000-0000000000a1', displayName: 'Ana Analyst' },
    at: '2026-11-28T09:00:00Z',
  },
};
const page = (items: QueryObservableList['items'], falsePositives = 1): QueryObservableList => ({
  items,
  page: 1,
  pageSize: 25,
  total: items.length,
  falsePositives,
  assetMatches: 0,
  facets: { types: [{ value: 'ip', label: 'IP', count: items.length }], lastSeen: [] },
});

describe('False positives on a real Query', () => {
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
  async function next(method: string, part: string) {
    for (let i = 0; i < 50; i++) {
      const found = http().match((r) => r.method === method && r.urlWithParams.includes(part));
      if (found.length) {
        return found[0];
      }
      await tick();
    }
    throw new Error(`no ${method} ${part}`);
  }
  const button = (label: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.replace(/\s+/g, ' ').trim() === label,
    );
  const observablesUrl = `/api/v1/queries/${S7_QUERY.id}/observables`;

  async function open(url: string, first: QueryObservableList, role: 'admin' | 'viewer' = 'admin') {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role }, { observables: 'backend' }),
      ],
    });
    harness = await RouterTestingHarness.create(url);
    (await next('GET', `/api/v1/queries/${S7_QUERY.id}`)).flush(S7_QUERY);
    const req = await next('GET', observablesUrl);
    const sent = req.request.urlWithParams;
    req.flush(first);
    await settle();
    return sent;
  }

  it('hides False positives by default and offers to show them', async () => {
    const sent = await open(`/queries/${S7_QUERY.id}/observables`, page([IP]));
    expect(sent).not.toContain('fp=');
    expect(root().textContent).toContain('1 false positive hidden');
    button('Show')?.click();
    expect(
      (await next('GET', `${observablesUrl}?show=tracked&fp=include`)).request.urlWithParams,
    ).toContain('fp=include');
  });

  it('shows a marked Observable muted with its badge when included', async () => {
    await open(`/queries/${S7_QUERY.id}/observables?fp=include`, page([IP, MARKED]));
    const row = root().querySelector('tr[data-false-positive="true"]');
    expect(row?.textContent).toContain('198.51.100.8');
    expect(row?.textContent).toContain('False positive · all Queries');
  });

  it('marks the selected Observables, then reloads Observables and Runs', async () => {
    await open(`/queries/${S7_QUERY.id}/observables`, page([IP], 0));
    (root().querySelector('tbody [role="checkbox"]') as HTMLElement).click();
    await settle();
    expect(root().textContent).toContain('1 selected');
    button('Mark as false positive')?.click();
    await settle();
    [...document.querySelectorAll<HTMLButtonElement>('hlm-dialog-content button')]
      .find((b) => b.textContent?.trim() === 'Mark as false positive')
      ?.click();
    const post = await next('POST', `/api/v1/queries/${S7_QUERY.id}/false-positives`);
    expect(post.request.body).toEqual({
      observables: [{ type: 'ip', value: '198.51.100.7' }],
      reason: 'not-target',
      scope: 'query',
    });
    post.flush(null, { status: 204, statusText: 'No Content' });
    (await next('GET', observablesUrl)).flush(page([], 1));
    await settle();
    expect(root().textContent).not.toContain('1 selected');
  });

  it('unmarks a selected False positive', async () => {
    await open(`/queries/${S7_QUERY.id}/observables?fp=only`, page([MARKED]));
    (root().querySelector('tbody [role="checkbox"]') as HTMLElement).click();
    await settle();
    button('Unmark 1')?.click();
    const post = await next('POST', `/api/v1/queries/${S7_QUERY.id}/false-positives/remove`);
    expect(post.request.body).toEqual({ observables: [{ type: 'ip', value: '198.51.100.8' }] });
    post.flush(null, { status: 204, statusText: 'No Content' });
    (await next('GET', observablesUrl)).flush(page([], 0));
  });

  it('has no selection for a Viewer', async () => {
    await open(`/queries/${S7_QUERY.id}/observables`, page([IP], 0), 'viewer');
    expect(root().querySelector('tbody [role="checkbox"]')).toBeNull();
  });
});
