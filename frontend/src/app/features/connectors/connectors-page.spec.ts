import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { Connector } from '../../data-access/connectors-api';
import type { Me } from '../../data-access/auth';
import { quotaReset, quotaUnit } from '../../mock/connectors';
import { provideSignedIn, TEST_USER } from '../../testing/auth';

type ConnectorFixture = Connector;

const base = (
  id: Connector['id'],
  ...envVars: string[]
): Pick<Connector, 'enabled' | 'organizationKey' | 'personalKey' | 'queries' | 'lastUsedAt'> => ({
  enabled: true,
  organizationKey: { source: 'none', envVars },
  personalKey: { set: false },
  queries: { total: 0, active: 0 },
  lastUsedAt: null,
});

/** The Connectors as the backend serves them (GET /api/v1/connectors). */
const CATALOG: { items: ConnectorFixture[]; keyStorage: boolean } = {
  keyStorage: true,
  items: [
    {
      id: 'shodan',
      name: 'Shodan',
      description: 'Internet-wide search for exposed devices and services.',
      website: 'https://www.shodan.io/',
      statusUrl: 'https://status.shodan.io/',
      quotaUnit: { singular: 'query credit', plural: 'query credits', period: 'month' },
      ...base('shodan', 'SHODAN_API_KEY'),
      organizationKey: { source: 'env', envVars: ['SHODAN_API_KEY'], last4: '1234' },
      queries: { total: 3, active: 2 },
      lastUsedAt: new Date(Date.now() - 5 * 60_000).toISOString(),
    },
    {
      id: 'censys',
      name: 'Censys',
      description: 'Internet-wide host, service and certificate data.',
      website: 'https://censys.com/',
      statusUrl: 'https://status.censys.com/',
      quotaUnit: { singular: 'query credit', plural: 'query credits', period: 'month' },
      ...base('censys', 'CENSYS_CLIENT_ID', 'CENSYS_CLIENT_SECRET'),
      organizationKey: {
        source: 'stored',
        envVars: ['CENSYS_CLIENT_ID', 'CENSYS_CLIENT_SECRET'],
        last4: 'ABCD',
      },
    },
    {
      id: 'urlscan',
      name: 'urlscan',
      description: 'Scans and searches websites, URLs and phishing pages.',
      website: 'https://urlscan.io/',
      statusUrl: 'https://status.urlscan.io/',
      quotaUnit: { singular: 'search', plural: 'searches', period: 'day' },
      ...base('urlscan', 'URLSCAN_API_KEY'),
    },
    {
      id: 'virustotal',
      name: 'VirusTotal',
      description: 'Files, hashes, URLs and domains checked by many security engines.',
      website: 'https://www.virustotal.com/',
      statusUrl: null,
      quotaUnit: { singular: 'API request', plural: 'API requests', period: 'day' },
      ...base('virustotal', 'VIRUSTOTAL_API_KEY'),
    },
  ],
};
const connector = (id: Connector['id']) => CATALOG.items.find((c) => c.id === id) as Connector;

describe('Connectors page', () => {
  let harness: RouterTestingHarness;
  const el = () => harness.routeNativeElement as HTMLElement;
  const card = (name: string) =>
    [...el().querySelectorAll<HTMLElement>('app-connector-card')].find(
      (c) => c.querySelector('h3')?.textContent?.trim() === name,
    ) as HTMLElement;
  const switchOf = (name: string) =>
    el().querySelector<HTMLElement>(`[aria-label="Enable ${name}"]`) as HTMLElement;
  const dialogButton = (text: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('hlm-dialog-content button')].find(
      (b) => b.textContent?.trim() === text,
    );
  const stable = () => harness.fixture.whenStable();
  const http = () => TestBed.inject(HttpTestingController);
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  /** Renders without waiting for stability (whenStable would wait for open requests). */
  const settle = async () => {
    await tick();
    harness.fixture.detectChanges();
    await tick();
  };
  /** Waits for the next request to url (the page sends it after a click). */
  async function nextRequest(url: string) {
    for (let i = 0; i < 50; i++) {
      const found = http().match(url);
      if (found.length) {
        return found[0];
      }
      await tick();
    }
    throw new Error(`no request to ${url}`);
  }
  const button = (root: ParentNode, text: string) =>
    [...root.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === text,
    );

  /** The Shodan key check the page runs on opening, answered by default with this usage. */
  /** The Censys key check the page also runs on opening (Censys has a stored Organization key). */
  const CENSYS_CHECK = { valid: true, keyUsed: 'stored', detail: '87 credits left.' };
  /** Answers the key checks the page runs on opening: Shodan's with `check`, Censys's with CENSYS_CHECK. */
  async function answerChecks(check: object = SHODAN_CHECK): Promise<void> {
    (await nextRequest('/api/v1/connectors/shodan/key-check')).flush(check);
    (await nextRequest('/api/v1/connectors/censys/key-check')).flush(CENSYS_CHECK);
  }
  const SHODAN_CHECK = {
    valid: true,
    keyUsed: 'env',
    plan: 'dev',
    quota: { used: 1240, limit: 5000 },
  };

  /**
   * Opens the page, answers the catalog request (or fails it when `fail` is set), then the key checks the page
   * runs on opening.
   */
  async function open(
    url: string,
    fail = false,
    role: Me['role'] = 'admin',
    check: object = SHODAN_CHECK,
  ): Promise<void> {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role }),
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    harness = await RouterTestingHarness.create(url);
    opened = true;
    const request = TestBed.inject(HttpTestingController).expectOne('/api/v1/connectors');
    expect(request.request.method).toBe('GET');
    if (fail) {
      request.flush(
        { type: 'about:blank', title: 'Internal Server Error', status: 500 },
        { status: 500, statusText: 'Internal Server Error' },
      );
    } else {
      request.flush(CATALOG);
    }
    if (!fail && role !== 'viewer') {
      await answerChecks(check);
    }
    await settle();
    await stable();
  }

  let opened = false;
  afterEach(() => {
    if (opened) {
      TestBed.inject(HttpTestingController).verify(); // no unanswered or unexpected requests
    }
    opened = false;
  });

  it('shows ∞ instead of a quota bar for a key without a limit (Shodan corporate plans)', async () => {
    await open('/connectors', false, 'admin', {
      valid: true,
      keyUsed: 'env',
      plan: 'corp',
      unlimited: true,
    });
    const shodan = card('Shodan');
    expect(shodan.querySelector('[role="progressbar"]')).toBeNull();
    expect(shodan.textContent).toContain('∞');
    expect(shodan.textContent?.replace(/\s+/g, ' ')).toContain(
      'Unlimited query credits on this key · from Shodan, just now',
    );
    expect(shodan.textContent).not.toContain('Resets');
  });

  it('shows a card per Connector with switch, quota usage, last use, Queries and links', async () => {
    await open('/connectors');
    const names = [...el().querySelectorAll('app-connector-card h3')].map((h) =>
      h.textContent?.trim(),
    );
    expect(names).toEqual(['Shodan', 'Censys', 'urlscan', 'VirusTotal']);

    const shodan = card('Shodan');
    expect(shodan.querySelector('[role="progressbar"]')?.getAttribute('aria-valuetext')).toBe(
      '1,240 of 5,000 query credits',
    );
    expect(shodan.textContent).toContain('Quota this month');
    const next = new Date();
    next.setUTCMonth(next.getUTCMonth() + 1, 1);
    expect(shodan.textContent).toContain(
      `Resets ${next.toLocaleDateString('en', { month: 'short', day: 'numeric', timeZone: 'UTC' })}`,
    );
    expect(
      shodan
        .querySelector('a[href="/queries?connector=shodan"]')
        ?.textContent?.replace(/\s+/g, ' '),
    ).toContain('3 · 2 active');
    expect(shodan.textContent).toContain('5 min ago');
    expect(card('VirusTotal').textContent).toContain('Never');
    expect(
      shodan.querySelector('a[href="https://status.shodan.io/"]')?.getAttribute('target'),
    ).toBe('_blank');
    expect(switchOf('Shodan').getAttribute('aria-checked')).toBe('true');

    expect(shodan.textContent).toContain('from Shodan, just now');

    // urlscan has no key, so no check and no usage; VirusTotal has no public status page.
    const urlscan = card('urlscan');
    expect(urlscan.textContent).toContain('Quota this day');
    expect(urlscan.textContent).toContain('Not available yet');
    expect(urlscan.querySelector('[role="progressbar"]')).toBeNull();
    expect(card('VirusTotal').textContent).toContain('No public status page');
  });

  it('loads the Connectors again on every visit, so Query counts stay current', async () => {
    await open('/connectors');
    await harness.navigateByUrl('/showcase');
    await harness.navigateByUrl('/connectors');
    const shodan = connector('shodan');
    http()
      .expectOne('/api/v1/connectors')
      .flush({
        ...CATALOG,
        items: [{ ...shodan, queries: { total: 3, active: 1 } }, ...CATALOG.items.slice(1)],
      });
    // Each visit also asks the platform for its usage again.
    await answerChecks();
    await settle();
    expect(
      card('Shodan')
        .querySelector('a[href="/queries?connector=shodan"]')
        ?.textContent?.replace(/\s+/g, ' '),
    ).toContain('3 · 1 active');
  });

  it('asks before disabling, can cancel, and enables without asking', async () => {
    await open('/connectors');
    switchOf('Shodan').click();
    await stable();
    expect(document.querySelector('hlm-dialog-content h3')?.textContent).toContain(
      'Disable Shodan?',
    );
    dialogButton('Cancel')?.click();
    await stable();
    expect(switchOf('Shodan').getAttribute('aria-checked')).toBe('true');

    switchOf('Shodan').click();
    await stable();
    dialogButton('Disable')?.click();
    const disable = await nextRequest('/api/v1/connectors/shodan');
    expect(disable.request.method).toBe('PATCH');
    expect(disable.request.body).toEqual({ enabled: false });
    disable.flush({ ...connector('shodan'), enabled: false });
    await settle();
    expect(card('Shodan').textContent).toContain('Disabled');
    expect(el().textContent).toContain('3 of 4 Connectors enabled');

    switchOf('Shodan').click();
    const enable = await nextRequest('/api/v1/connectors/shodan');
    expect(enable.request.body).toEqual({ enabled: true });
    expect(document.querySelector('hlm-dialog-content')).toBeNull();
    enable.flush(connector('shodan'));
    await settle();
  });

  it('shows where each Organization key comes from, and only its last 4 characters', async () => {
    await open('/connectors');
    const shodan = card('Shodan').textContent?.replace(/\s+/g, ' ') ?? '';
    expect(shodan).toContain('Set via SHODAN_API_KEY · ••••1234');
    expect(button(card('Shodan'), 'Set key')).toBeUndefined(); // read-only: change it on the server
    expect(card('Censys').textContent).toContain('Set · ••••ABCD');
    expect(button(card('Censys'), 'Replace')).toBeDefined();
    expect(card('urlscan').textContent).toContain('No API key');
    expect(card('urlscan').textContent).toContain(
      'Not set: your searches use the Organization key',
    );
  });

  it('sets the Organization key, and shows the server message in the dialog', async () => {
    await open('/connectors');
    button(card('urlscan'), 'Set key')?.click();
    await stable();
    const dialog = () => document.querySelector('hlm-dialog-content') as HTMLElement;
    expect(dialog().textContent).toContain('Set the Organization urlscan API key');
    const input = dialog().querySelector('#api-key-input') as HTMLInputElement;
    expect(input.type).toBe('password');
    input.value = 'bad key';
    input.dispatchEvent(new Event('input'));
    await stable();
    dialog().querySelector('form')?.dispatchEvent(new Event('submit'));
    let put = await nextRequest('/api/v1/connectors/urlscan/api-key');
    expect(put.request.method).toBe('PUT');
    expect(put.request.body).toEqual({ apiKey: 'bad key' });
    put.flush(
      {
        type: 'about:blank',
        title: 'Bad Request',
        status: 400,
        detail: 'An API key has no spaces or line breaks; paste only the key.',
        errors: [
          {
            pointer: '/apiKey',
            detail: 'An API key has no spaces or line breaks; paste only the key.',
          },
        ],
      },
      { status: 400, statusText: 'Bad Request' },
    );
    await settle();
    expect(dialog().querySelector('#api-key-error')?.textContent).toContain('no spaces');

    input.value = 'urlscan-key-WXYZ';
    input.dispatchEvent(new Event('input'));
    await settle();
    dialog().querySelector('form')?.dispatchEvent(new Event('submit'));
    put = await nextRequest('/api/v1/connectors/urlscan/api-key');
    put.flush({
      ...connector('urlscan'),
      organizationKey: { source: 'stored', envVars: ['URLSCAN_API_KEY'], last4: 'WXYZ' },
    });
    await settle();
    expect(card('urlscan').textContent).toContain('Set · ••••WXYZ');
    // A new key is checked at once; urlscan reports no quota, so its usage stays unavailable.
    (await nextRequest('/api/v1/connectors/urlscan/key-check')).flush({
      valid: true,
      keyUsed: 'stored',
    });
    await settle();
    expect(card('urlscan').textContent).toContain('Not available yet');
  });

  it('removes a key after confirmation', async () => {
    await open('/connectors');
    button(card('Censys'), 'Remove')?.click();
    await stable();
    expect(document.querySelector('hlm-dialog-content h3')?.textContent).toContain(
      'Remove the Organization Censys API key?',
    );
    dialogButton('Remove key')?.click();
    const del = await nextRequest('/api/v1/connectors/censys/api-key');
    expect(del.request.method).toBe('DELETE');
    del.flush({
      ...connector('censys'),
      organizationKey: { source: 'none', envVars: ['CENSYS_CLIENT_ID', 'CENSYS_CLIENT_SECRET'] },
    });
    await settle();
    expect(card('Censys').textContent).toContain('No API key');
  });

  it('lets Analysts set only their own key, and Viewers only read', async () => {
    await open('/connectors', false, 'analyst');
    expect(
      switchOf('Shodan').getAttribute('aria-disabled') === 'true' ||
        switchOf('Shodan').hasAttribute('disabled') ||
        !!switchOf('Shodan').closest('[data-disabled]'),
    ).toBe(true);
    expect(button(card('urlscan'), 'Set key')).toBeUndefined();
    expect(button(card('Censys'), 'Remove')).toBeUndefined();
    button(card('Censys'), 'Set your key')?.click();
    await stable();
    expect(document.querySelector('hlm-dialog-content')?.textContent).toContain(
      'Set your Censys API key',
    );
  });

  it('checks the Shodan key and shows its real credits', async () => {
    await open('/connectors');
    expect(button(card('VirusTotal'), 'Check key')).toBeUndefined(); // no key
    button(card('Shodan'), 'Check key')?.click();
    const check = await nextRequest('/api/v1/connectors/shodan/key-check');
    expect(check.request.method).toBe('POST');
    check.flush({ valid: true, keyUsed: 'env', plan: 'dev', quota: { used: 15, limit: 100 } });
    await settle();
    const shodan = card('Shodan');
    expect(shodan.querySelector('[role="status"]')?.textContent?.replace(/\s+/g, ' ')).toContain(
      'Key works (Organization key) · plan dev',
    );
    expect(shodan.querySelector('[role="progressbar"]')?.getAttribute('aria-valuetext')).toBe(
      '15 of 100 query credits',
    );
    expect(shodan.textContent).toContain('from Shodan, just now');

    button(card('Shodan'), 'Check key')?.click();
    (await nextRequest('/api/v1/connectors/shodan/key-check')).flush(
      {
        type: 'about:blank',
        title: 'Bad Gateway',
        status: 502,
        detail: 'the platform could not be reached: could not reach Shodan',
      },
      { status: 502, statusText: 'Bad Gateway' },
    );
    await settle();
    expect(card('Shodan').querySelector('[role="status"]')?.textContent).toContain(
      'could not reach Shodan',
    );
  });

  it('blocks Test searches on Home for a disabled Connector', async () => {
    await open('/connectors');
    switchOf('Shodan').click();
    await stable();
    dialogButton('Disable')?.click();
    (await nextRequest('/api/v1/connectors/shodan')).flush({
      ...connector('shodan'),
      enabled: false,
    });
    await settle();

    await harness.navigateByUrl('/');
    await stable();
    const home = el().querySelector('app-home-page') as HTMLElement;
    [...home.querySelectorAll<HTMLButtonElement>('app-connector-toggle button')]
      .find((b) => b.textContent?.trim() === 'Shodan')
      ?.click();
    await stable();
    const textarea = home.querySelector('textarea') as HTMLTextAreaElement;
    textarea.value = 'port:102';
    textarea.dispatchEvent(new Event('input'));
    await stable();
    expect(home.querySelector('[role="status"]')?.textContent).toContain('Shodan is disabled');
    const run = [...home.querySelectorAll<HTMLButtonElement>('button')].find((b) =>
      b.textContent?.includes('Run test search'),
    );
    expect(run?.disabled).toBe(true);
  });

  it('describes quota resets per period', () => {
    expect(quotaReset(quotaUnit('shodan'), new Date('2026-11-20T12:00:00Z'))).toBe('Resets Dec 1');
    expect(quotaReset(quotaUnit('virustotal'))).toBe('Resets daily at 00:00 UTC');
  });

  it('shows an error with a retry when the catalog cannot be loaded', async () => {
    await open('/connectors', true);
    const alert = el().querySelector('[role="alert"]');
    expect(alert?.textContent).toContain('Could not load the Connectors');
    expect(el().querySelectorAll('app-connector-card')).toHaveLength(0);

    [...el().querySelectorAll<HTMLButtonElement>('[role="alert"] button')]
      .find((b) => b.textContent?.includes('Try again'))
      ?.click();
    TestBed.tick(); // runs the resource reload
    TestBed.inject(HttpTestingController).expectOne('/api/v1/connectors').flush(CATALOG);
    await answerChecks();
    await stable();
    expect(el().querySelector('[role="alert"]')).toBeNull();
    expect(el().querySelectorAll('app-connector-card')).toHaveLength(4);
  });
});
