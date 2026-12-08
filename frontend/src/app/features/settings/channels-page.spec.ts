import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { Channel } from '../../data-access/channels-api';
import { NO_INTEGRATIONS, provideSignedIn, TEST_USER } from '../../testing/auth';

const SLACK: Channel = {
  id: '019c1d6e-0000-7000-8000-0000000000c1',
  name: 'CTI alerts',
  kind: 'slack',
  target: '#cti-alerts',
  createdAt: '2026-11-28T09:00:00Z',
  updatedAt: '2026-11-28T09:00:00Z',
};

describe('Settings → Channels', () => {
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
  const button = (text: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === text || b.getAttribute('aria-label') === text,
    );
  /** A button inside the open dialog (the page has an "Add Channel" button too). */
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

  async function open(role: 'admin' | 'analyst' = 'admin', channels: Channel[] = [SLACK]) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role }, { channels: 'backend' }),
      ],
    });
    harness = await RouterTestingHarness.create('/settings/channels');
    if (role === 'admin') {
      (await next('GET', '/api/v1/channels')).flush({ items: channels });
    }
    await settle();
  }

  it('lists the Channels with kind and destination, with tabs to Users', async () => {
    await open();
    const row = el().querySelector('tbody tr')?.textContent?.replace(/\s+/g, ' ');
    expect(row).toContain('CTI alerts');
    expect(row).toContain('Slack');
    expect(row).toContain('#cti-alerts');
    const tabs = [...el().querySelectorAll('nav[aria-label="Settings sections"] a')];
    expect(tabs.map((a) => a.textContent?.trim())).toEqual(['Users', 'Channels']);
    expect(tabs[1].getAttribute('aria-current')).toBe('page');
  });

  it('shows an empty state without Channels', async () => {
    await open('admin', []);
    expect(el().textContent).toContain('No Channels yet');
  });

  it('adds a Channel: checks the destination first, then shows a taken name on the field', async () => {
    await open();
    button('Add Channel')?.click();
    await settle();
    await setValue('channel-name', 'SOC mailbox');
    dialogButton('Email')?.click();
    await settle();
    await setValue('channel-target', 'not an address');
    dialogButton('Add Channel')?.click();
    await settle();
    expect(document.getElementById('channel-target-hint')?.textContent).toContain(
      'valid email address',
    );
    await setValue('channel-target', 'soc@example.org');
    dialogButton('Add Channel')?.click();
    const post = await next('POST', '/api/v1/channels');
    expect(post.request.body).toEqual({
      name: 'SOC mailbox',
      kind: 'email',
      target: 'soc@example.org',
    });
    post.flush(
      {
        type: 'about:blank',
        title: 'Conflict',
        status: 409,
        detail: 'A Channel with this name already exists.',
        errors: [{ pointer: '/name', detail: 'A Channel with this name already exists.' }],
      },
      { status: 409, statusText: 'Conflict' },
    );
    await settle();
    expect(document.getElementById('channel-name-error')?.textContent).toContain('already exists');
  });

  it('edits a Channel and shows why a Channel in use cannot be deleted', async () => {
    await open();
    button('Edit CTI alerts')?.click();
    await settle();
    expect((document.getElementById('channel-target') as HTMLInputElement).value).toBe(
      '#cti-alerts',
    );
    await setValue('channel-target', 'threat-intel');
    button('Save changes')?.click();
    const patch = await next('PATCH', `/api/v1/channels/${SLACK.id}`);
    expect(patch.request.body).toEqual({
      name: 'CTI alerts',
      kind: 'slack',
      target: '#threat-intel',
    });
    patch.flush({ ...SLACK, target: '#threat-intel' });
    (await next('GET', '/api/v1/channels')).flush({
      items: [{ ...SLACK, target: '#threat-intel' }],
    });
    await settle();
    expect(el().querySelector('[role="status"]')?.textContent).toContain('CTI alerts is changed.');

    button('Delete CTI alerts')?.click();
    await settle();
    button('Delete Channel')?.click();
    (await next('DELETE', `/api/v1/channels/${SLACK.id}`)).flush(
      {
        type: 'about:blank',
        title: 'Conflict',
        status: 409,
        detail:
          '2 Alert rules use this Channel. Point them to another Channel or remove them first.',
      },
      { status: 409, statusText: 'Conflict' },
    );
    await settle();
    expect(document.querySelector('hlm-dialog-content [role="alert"]')?.textContent).toContain(
      '2 Alert rules use this Channel',
    );
  });

  it('is for Admins only', async () => {
    await open('analyst');
    for (let i = 0; i < 50 && TestBed.inject(Router).url !== '/'; i++) {
      await tick();
    }
    expect(TestBed.inject(Router).url).toBe('/');
  });

  it('shows how each kind sends, and sets the Slack bot token', async () => {
    await open();
    const card = () => el().querySelector('app-channel-integrations-card') as HTMLElement;
    const text = () => card().textContent?.replace(/\s+/g, ' ') ?? '';
    const email = card().querySelector('li')?.textContent ?? '';
    expect(email).toContain('Email');
    expect(email).toContain('Not set up');
    expect(text()).toContain('INTELCRON_SMTP_HOST');
    expect(text()).toContain(
      'No bot token yet. Set one here, or with the environment variable SLACK_BOT_TOKEN.',
    );

    button('Set the Slack token')?.click();
    await settle();
    expect(document.querySelector('hlm-dialog-content h3')?.textContent).toContain(
      'Slack bot token',
    );
    dialogButton('Save token')?.click();
    await settle();
    expect(document.getElementById('integration-token-error')?.textContent).toContain(
      'Enter the bot token.',
    );
    await setValue('integration-token', ' xoxb-1-abcd ');
    dialogButton('Save token')?.click();
    const put = await next('PUT', '/api/v1/channel-integrations/slack');
    expect(put.request.body).toEqual({ token: 'xoxb-1-abcd' });
    put.flush({
      ...NO_INTEGRATIONS,
      slack: { source: 'stored', last4: 'abcd', envVar: 'SLACK_BOT_TOKEN', serverUrl: null },
    });
    await settle();
    expect(text()).toContain('Bot token ••••abcd, set here.');
    expect(button('Remove the Slack token')).toBeTruthy();
    expect(el().querySelector('[role="status"]')?.textContent).toContain(
      'The Slack bot token is saved.',
    );
  });

  it('asks for the Mattermost server and shows the server’s field error', async () => {
    await open();
    button('Set the Mattermost token')?.click();
    await settle();
    await setValue('integration-server', 'chat');
    await setValue('integration-token', 'mm-token');
    dialogButton('Save token')?.click();
    const put = await next('PUT', '/api/v1/channel-integrations/mattermost');
    expect(put.request.body).toEqual({ token: 'mm-token', serverUrl: 'chat' });
    put.flush(
      {
        type: 'about:blank',
        title: 'Bad Request',
        status: 400,
        errors: [{ pointer: '/serverUrl', detail: 'Enter the Mattermost server’s address.' }],
      },
      { status: 400, statusText: 'Bad Request' },
    );
    await settle();
    expect(document.getElementById('integration-server-error')?.textContent).toContain(
      'Enter the Mattermost server’s address.',
    );
  });

  it('sends a test message and shows the platform’s reason when it fails', async () => {
    await open();
    button('Send a test message to CTI alerts')?.click();
    (await next('POST', `/api/v1/channels/${SLACK.id}/test`)).flush({
      sentAt: '2026-12-01T12:00:00Z',
    });
    await settle();
    expect(el().querySelector('[role="status"]')?.textContent).toContain(
      'Test message sent to CTI alerts.',
    );

    button('Send a test message to CTI alerts')?.click();
    (await next('POST', `/api/v1/channels/${SLACK.id}/test`)).flush(
      {
        type: 'about:blank',
        title: 'Bad Gateway',
        status: 502,
        detail: 'The Slack app is not in #cti-alerts: invite it to the channel first.',
      },
      { status: 502, statusText: 'Bad Gateway' },
    );
    await settle();
    expect(el().querySelector('[role="alert"]')?.textContent).toContain(
      'Test message to CTI alerts failed: The Slack app is not in #cti-alerts',
    );
  });

  it('shows each Channel’s last delivery, and why it failed', async () => {
    const at = new Date(Date.now() - 5 * 60_000).toISOString();
    await open('admin', [
      { ...SLACK, lastDelivery: { status: 'sent', at } },
      {
        ...SLACK,
        id: '019c1d6e-0000-7000-8000-0000000000c2',
        name: 'SOC',
        kind: 'email',
        target: 'soc@example.org',
        lastDelivery: {
          status: 'failed',
          at,
          error: 'The mail server refused the message (SMTP 550).',
        },
      },
      { ...SLACK, id: '019c1d6e-0000-7000-8000-0000000000c3', name: 'New', lastDelivery: null },
    ]);
    const cells = [...el().querySelectorAll('tbody tr')].map((r) => r.querySelectorAll('td')[3]);
    expect(cells[0].textContent).toContain('Sent 5');
    expect(cells[1].textContent).toContain('Failed 5');
    expect(cells[1].textContent).toContain('SMTP 550');
    expect(cells[1].querySelector('.text-destructive')).toBeTruthy();
    expect(cells[2].textContent).toContain('Nothing sent yet');
  });
});
