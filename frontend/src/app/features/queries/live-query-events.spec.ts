import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { QueryEvent } from '../../data-access/events-api';
import type { Run } from '../../data-access/queries-api';
import { provideSignedIn, TEST_USER } from '../../testing/auth';
import { S7_QUERY } from '../../testing/queries';

/** n days ago, to the minute, as the API sends it (RFC 3339, UTC). */
const daysAgo = (n: number) =>
  new Date(Math.floor((Date.now() - n * 86_400_000) / 60_000) * 60_000).toISOString();
const hhmm = (d: Date) =>
  `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
const ADVISORY: QueryEvent = {
  id: '019c1d6e-0000-7000-8000-0000000000e1',
  name: 'NCSC advisory: patch AK-SM',
  date: daysAgo(3),
  category: 'advisory',
  url: 'https://advisories.ncsc.nl/',
  exposure: { before: 90, after: 50, pct: -44 },
  createdAt: '2026-11-28T09:00:00Z',
  updatedAt: '2026-11-28T09:00:00Z',
};

describe('Events on a real Query', () => {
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
  async function next(method: string, url: string) {
    for (let i = 0; i < 50; i++) {
      const found = http().match((r) => r.method === method && r.url.endsWith(url));
      if (found.length) {
        return found[0];
      }
      await tick();
    }
    throw new Error(`no ${method} ${url}`);
  }
  const button = (label: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === label || b.getAttribute('aria-label') === label,
    );
  const eventsUrl = `/api/v1/queries/${S7_QUERY.id}/events`;

  async function open(
    role: 'admin' | 'viewer' = 'admin',
    events: QueryEvent[] = [ADVISORY],
    runs: Run[] = [],
  ) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(
          { ...TEST_USER, role },
          { events: 'backend', runs: { items: runs, page: 1, pageSize: 50, total: runs.length } },
        ),
      ],
    });
    harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}`);
    (await next('GET', `/api/v1/queries/${S7_QUERY.id}`)).flush(S7_QUERY);
    (await next('GET', eventsUrl)).flush({ items: events });
    await settle();
  }

  it('lists the Events with the exposure change from the server', async () => {
    await open();
    const events = root()
      .querySelector('section[aria-labelledby="events-title"]')
      ?.textContent?.replace(/\s+/g, ' ');
    expect(events).toContain('NCSC advisory: patch AK-SM');
    expect(events).toContain('Advisory');
    // Shown in local time.
    expect(events).toContain(hhmm(new Date(ADVISORY.date)));
    expect(
      root()
        .querySelector('section[aria-labelledby="events-title"] time')
        ?.getAttribute('datetime'),
    ).toBe(ADVISORY.date);
    expect(events).toContain('−44% Results after (7 days)');
    expect(button('Add event')).toBeDefined();
  });

  it('edits an Event in the dialog (PATCH with every field, the time in UTC) and removes one', async () => {
    await open();
    button('Edit event NCSC advisory: patch AK-SM')?.click();
    await settle();
    const name = document.getElementById('event-name') as HTMLInputElement;
    expect(name.value).toBe(ADVISORY.name);
    name.value = 'NCSC advisory (updated)';
    name.dispatchEvent(new Event('input'));
    const time = document.getElementById('event-time') as HTMLInputElement;
    expect(time.value).toBe(hhmm(new Date(ADVISORY.date)));
    time.value = '09:45';
    time.dispatchEvent(new Event('input'));
    await settle();
    button('Save changes')?.click();
    const patch = await next('PATCH', `${eventsUrl}/${ADVISORY.id}`);
    const local = new Date(ADVISORY.date);
    local.setHours(9, 45, 0, 0);
    expect(patch.request.body).toEqual({
      name: 'NCSC advisory (updated)',
      date: local.toISOString(),
      category: 'advisory',
      url: 'https://advisories.ncsc.nl/',
      note: '',
    });
    patch.flush({ ...ADVISORY, name: 'NCSC advisory (updated)' });
    (await next('GET', eventsUrl)).flush({
      items: [{ ...ADVISORY, name: 'NCSC advisory (updated)' }],
    });
    await settle();
    expect(root().textContent).toContain('NCSC advisory (updated)');

    button('Remove event NCSC advisory (updated)')?.click();
    (await next('DELETE', `${eventsUrl}/${ADVISORY.id}`)).flush(null, {
      status: 204,
      statusText: 'No Content',
    });
    (await next('GET', eventsUrl)).flush({ items: [] });
    await settle();
    expect(root().textContent).toContain('No events yet');
  });

  it('is read-only for a Viewer', async () => {
    await open('viewer');
    expect(root().textContent).toContain('NCSC advisory: patch AK-SM');
    expect(button('Add event')).toBeUndefined();
    expect(button('Edit event NCSC advisory: patch AK-SM')).toBeUndefined();
    expect(button('Remove event NCSC advisory: patch AK-SM')).toBeUndefined();
  });

  /** A complete Run n days ago. */
  const runAgo = (n: number, id = `r${n}`): Run => ({
    id,
    scheduledFor: daysAgo(n),
    status: 'succeeded',
    startedAt: daysAgo(n),
    finishedAt: daysAgo(n),
    pagesDone: 1,
    results: 100,
    totalAvailable: 100,
    capped: false,
    partial: false,
    quotaUsed: 1,
    failedPage: null,
    errorReason: null,
    uniqueObservables: 10,
    newObservables: 1,
    trigger: 'schedule',
  });
  const pressed = (label: string) => button(label)?.getAttribute('aria-pressed');

  it('opens the trend on "All" with a few complete Runs; a picked preset still applies', async () => {
    await open('admin', [], [runAgo(1)]);
    expect(pressed('All time')).toBe('true');
    expect(pressed('Last 7 days')).toBe('false');
    expect(root().querySelectorAll('ui-time-series-chart')).toHaveLength(2);

    button('Last 7 days')?.click();
    await settle();
    expect(pressed('Last 7 days')).toBe('true');
    expect(pressed('All time')).toBe('false');
    // The Run is still in the 7 days, so the charts stay.
    expect(root().querySelectorAll('ui-time-series-chart')).toHaveLength(2);
  });

  it('opens the trend on the last 7 days with more than a few complete Runs', async () => {
    await open(
      'admin',
      [],
      [1, 2, 3, 4].map((n) => runAgo(n)),
    );
    expect(pressed('Last 7 days')).toBe('true');
    expect(pressed('All time')).toBe('false');
  });

  it('marks an Event from today on the charts even when it is too early to compare', async () => {
    const yesterday = new Date(Date.now() - 86_400_000).toISOString();
    const run: Run = {
      id: 'r1',
      scheduledFor: yesterday,
      status: 'succeeded',
      startedAt: yesterday,
      finishedAt: yesterday,
      pagesDone: 1,
      results: 100,
      totalAvailable: 100,
      capped: false,
      partial: false,
      quotaUsed: 1,
      failedPage: null,
      errorReason: null,
      uniqueObservables: 101,
      newObservables: 101,
      trigger: 'schedule',
    };
    const today = {
      ...ADVISORY,
      id: 'e-today',
      name: 'Hack reported today',
      date: daysAgo(0),
      exposure: undefined,
    };
    await open('admin', [today], [run]);
    expect(root().textContent).toContain('Too early to compare');
    const captions = [...root().querySelectorAll('ui-time-series-chart figcaption')].map(
      (f) => f.textContent,
    );
    expect(captions.length).toBe(2);
    expect(captions.every((c) => c?.includes('Hack reported today'))).toBe(true);
  });
});
