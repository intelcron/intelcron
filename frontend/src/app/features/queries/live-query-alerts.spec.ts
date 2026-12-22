import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { AlertRule } from '../../data-access/alert-rules-api';
import type { AlertList } from '../../data-access/alerts-api';
import type { Channel } from '../../data-access/channels-api';
import { provideSignedIn, TEST_USER } from '../../testing/auth';
import { S7_QUERY } from '../../testing/queries';

const CHANNEL: Channel = {
  id: '019c1d6e-0000-7000-8000-0000000000c1',
  name: 'CTI alerts',
  kind: 'slack',
  target: '#cti-alerts',
  createdAt: '2026-11-28T09:00:00Z',
  updatedAt: '2026-11-28T09:00:00Z',
};
const RULE: AlertRule = {
  id: '019c1d6e-0000-7000-8000-0000000000d1',
  type: 'new-hit',
  enabled: true,
  channel: CHANNEL,
  newHitTypes: ['ip'],
  version: '1764320400000000',
  createdAt: '2026-11-28T09:00:00Z',
  updatedAt: '2026-11-28T09:00:00Z',
};

describe('Alerts tab of a real Query', () => {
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
  const rulesUrl = `/api/v1/queries/${S7_QUERY.id}/alert-rules`;

  async function open(role: 'admin' | 'viewer' = 'admin') {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role }, { channels: [CHANNEL], alertRules: 'backend' }),
      ],
    });
    harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}/alerts`);
    (await next('GET', `/api/v1/queries/${S7_QUERY.id}`)).flush(S7_QUERY);
    (await next('GET', rulesUrl)).flush({ items: [RULE] });
    await settle();
  }

  it('lists the rules with their Channel; an Admin adds one (the only Channel is preselected)', async () => {
    await open();
    expect(root().textContent).toContain('CTI alerts (Slack)');
    expect(root().textContent).toContain('A new IP is seen');
    button('Add Alert rule')?.click();
    await settle();
    button('Asset hit')?.click();
    await settle();
    expect(
      document.querySelector('hlm-dialog-content')?.textContent?.replace(/\s+/g, ' '),
    ).toContain('an Observable of a Tracked Observable type (IP, domain or URL)');
    [...document.querySelectorAll<HTMLButtonElement>('hlm-dialog-content button')]
      .find((b) => b.textContent?.trim() === 'Add Alert rule')
      ?.click();
    const post = await next('POST', rulesUrl);
    expect(post.request.body).toEqual({ type: 'asset-hit', channelId: CHANNEL.id, enabled: true });
    post.flush(
      { ...RULE, id: 'r2', type: 'asset-hit', newHitTypes: [] },
      { status: 201, statusText: 'Created' },
    );
    (await next('GET', rulesUrl)).flush({
      items: [RULE, { ...RULE, id: 'r2', type: 'asset-hit', newHitTypes: [] }],
    });
    await settle();
    expect(root().textContent).toContain('matches one of your Assets');
  });

  it('turns a rule off with If-Match, and removes it', async () => {
    await open();
    (
      root().querySelector('hlm-switch button, hlm-switch [role="switch"]') as HTMLElement | null
    )?.click();
    const patch = await next('PATCH', `${rulesUrl}/${RULE.id}`);
    expect(patch.request.headers.get('If-Match')).toBe(`"${RULE.version}"`);
    expect(patch.request.body).toMatchObject({
      type: 'new-hit',
      enabled: false,
      channelId: CHANNEL.id,
    });
    patch.flush({ ...RULE, enabled: false, version: '2' });
    (await next('GET', rulesUrl)).flush({ items: [{ ...RULE, enabled: false, version: '2' }] });
    await settle();
    expect(root().textContent).toContain('Off');

    button('Remove New hit rule to CTI alerts (Slack)')?.click();
    (await next('DELETE', `${rulesUrl}/${RULE.id}`)).flush(null, {
      status: 204,
      statusText: 'No Content',
    });
    (await next('GET', rulesUrl)).flush({ items: [] });
    await settle();
    expect(root().textContent).toContain('No Alert rules yet');
  });

  it('is read-only for a Viewer', async () => {
    await open('viewer');
    expect(root().textContent).toContain('CTI alerts (Slack)');
    expect(button('Add Alert rule')).toBeUndefined();
    expect(button('Remove New hit rule to CTI alerts (Slack)')).toBeUndefined();
  });

  const alertsUrl = `/api/v1/queries/${S7_QUERY.id}/alerts`;
  const ALERTS: AlertList = {
    page: 1,
    pageSize: 25,
    total: 2,
    open: 1,
    items: [
      {
        id: '019c1d6e-0000-7000-8000-0000000000e1',
        type: 'new-hit',
        ruleId: RULE.id,
        runId: '019c1d6e-0000-7000-8000-0000000000f1',
        firedAt: '2026-12-02T09:00:00Z',
        observable: { type: 'ip', value: '192.0.2.3' },
        summary: '192.0.2.3 (IP) seen for the first time',
        status: 'open',
        acknowledgedBy: null,
        acknowledgedAt: null,
        delivery: { status: 'failed', error: 'Slack rejected the bot token.' },
      },
      {
        id: '019c1d6e-0000-7000-8000-0000000000e2',
        type: 'volume-change',
        ruleId: null,
        runId: '019c1d6e-0000-7000-8000-0000000000f1',
        firedAt: '2026-12-02T08:00:00Z',
        observable: null,
        summary: 'Results rose from 10 to 30 (+200%) since the previous Run',
        status: 'acknowledged',
        acknowledgedBy: { id: TEST_USER.id, displayName: 'Jane Doe' },
        acknowledgedAt: '2026-12-02T09:30:00Z',
        delivery: { status: 'sent' },
      },
    ],
  };

  async function openWithAlerts(role: 'admin' | 'viewer' = 'admin', query = '') {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(
          { ...TEST_USER, role },
          { channels: [CHANNEL], alertRules: [RULE], alerts: 'backend' },
        ),
      ],
    });
    harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}/alerts${query}`);
    (await next('GET', `/api/v1/queries/${S7_QUERY.id}`)).flush(S7_QUERY);
    const list = await next('GET', alertsUrl);
    expect(list.request.params.get('status')).toBe(query.includes('status=all') ? null : 'open');
    list.flush(ALERTS);
    await settle();
  }
  const rows = () => [
    ...root().querySelectorAll('section[aria-labelledby="fired-title"] tbody tr'),
  ];

  it('lists the Alerts with what happened, their message and status; open ones first', async () => {
    await openWithAlerts();
    expect(rows()).toHaveLength(2);
    expect(rows()[0].textContent).toContain('192.0.2.3 (IP) seen for the first time');
    expect(rows()[0].textContent).toContain('Failed: Slack rejected the bot token.');
    expect(rows()[1].textContent).toContain('Acknowledged');
    expect(rows()[1].textContent).toContain('by Jane Doe');
    expect(root().textContent).toContain('1 open');

    button('All')?.click();
    const all = await next('GET', alertsUrl);
    expect(all.request.params.get('status')).toBeNull();
    expect(TestBed.inject(Router).url).toBe(`/queries/${S7_QUERY.id}/alerts?status=all`);
    all.flush(ALERTS);
  });

  it('reads All and the page from the URL, and goes back to page 1 for Open', async () => {
    await openWithAlerts('admin', '?status=all&page=2');
    expect(http().match(() => true)).toEqual([]);
    button('Open')?.click();
    const open = await next('GET', alertsUrl);
    expect(open.request.params.get('status')).toBe('open');
    expect(open.request.params.get('page')).toBe('1');
    expect(TestBed.inject(Router).url).toBe(`/queries/${S7_QUERY.id}/alerts`);
    open.flush(ALERTS);
  });

  it('acknowledges one Alert, and all open ones', async () => {
    await openWithAlerts();
    button('Acknowledge: 192.0.2.3 (IP) seen for the first time')?.click();
    const one = await next('POST', `${alertsUrl}/acknowledge`);
    expect(one.request.body).toEqual({ alertIds: [ALERTS.items[0].id] });
    one.flush({ acknowledged: 1 });
    (await next('GET', alertsUrl)).flush(ALERTS);
    await settle();

    button('Acknowledge all open')?.click();
    const all = await next('POST', `${alertsUrl}/acknowledge`);
    expect(all.request.body).toEqual({ all: true });
    all.flush({ acknowledged: 1 });
    (await next('GET', alertsUrl)).flush({ ...ALERTS, open: 0 });
  });

  it('offers no Acknowledge to a Viewer', async () => {
    await openWithAlerts('viewer');
    expect(button('Acknowledge all open')).toBeUndefined();
    expect(button('Acknowledge: 192.0.2.3 (IP) seen for the first time')).toBeUndefined();
  });

  it('says an Anomaly rule is still learning', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(TEST_USER, {
          channels: [CHANNEL],
          alertRules: [
            {
              ...RULE,
              type: 'anomaly',
              newHitTypes: [],
              sensitivity: 'medium',
              learning: { runs: 9, needed: 14 },
            },
          ],
        }),
      ],
    });
    harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}/alerts`);
    (await next('GET', `/api/v1/queries/${S7_QUERY.id}`)).flush(S7_QUERY);
    await settle();
    expect(root().textContent).toContain('Learning: 9 of 14 complete Runs before it can fire.');
  });
});
