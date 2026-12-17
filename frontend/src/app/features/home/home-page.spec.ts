import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { ConnectorList } from '../../data-access/connectors-api';
import type { TestSearchResult } from '../../data-access/test-search-api';
import { provideSignedIn } from '../../testing/auth';
import { answerConnectors, CONNECTOR_CATALOG, withConnector } from '../../testing/connectors';

/** A Test search answer as the backend sends it. */
export const SHODAN_RESULT: TestSearchResult = {
  totalResults: 1234,
  quota: { estimate: 1, used: 1 },
  durationMs: 2100,
  keyUsed: 'env',
  observableCounts: [
    { type: 'ip', count: 3 },
    { type: 'domain', count: 3 },
    { type: 'url', count: 2 },
    { type: 'hash', count: 0 },
    { type: 'asn', count: 3 },
    { type: 'port', count: 4 },
  ],
  sample: [
    { indicator: '198.51.100.7', context: '443/tcp · nginx · Danfoss AK-SM 800 · NL' },
    { indicator: '192.0.2.10', context: '8080/tcp · Login' },
  ],
};

describe('Home page', () => {
  let harness: RouterTestingHarness;
  const http = () => TestBed.inject(HttpTestingController);
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  /** Renders without waiting for stability (whenStable would wait for open requests). */
  const settle = async () => {
    await tick();
    harness.fixture.detectChanges();
    await tick();
  };
  const page = () =>
    (harness.routeNativeElement as HTMLElement).querySelector('app-home-page') as HTMLElement;
  const textarea = () => page().querySelector('textarea') as HTMLTextAreaElement;
  const runButton = () =>
    [...page().querySelectorAll<HTMLButtonElement>('button')].find((b) =>
      b.textContent?.includes('Run test search'),
    );
  const pick = async (name: string) => {
    [...page().querySelectorAll<HTMLButtonElement>('app-connector-toggle button')]
      .find((b) => b.textContent?.trim() === name)
      ?.click();
    await settle();
  };
  const type = async (value: string) => {
    textarea().value = value;
    textarea().dispatchEvent(new Event('input'));
    await settle();
  };
  async function nextSearch() {
    for (let i = 0; i < 50; i++) {
      const found = http().match((r) => r.url.endsWith('/test-search'));
      if (found.length) {
        return found[0];
      }
      await tick();
    }
    throw new Error('no Test search request');
  }

  async function open(catalog: ConnectorList = CONNECTOR_CATALOG): Promise<void> {
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn()],
    });
    harness = await RouterTestingHarness.create('/');
    await answerConnectors(catalog);
    await settle();
  }

  afterEach(() => http().verify());

  it('has a labelled query box with Connector choice, example placeholder and cost estimate', async () => {
    await open();
    expect(document.querySelector('label[for="home-query"]')?.textContent).toContain(
      'Query string',
    );
    // Censys is chosen first.
    expect(
      page().querySelector('app-connector-toggle [aria-pressed="true"]')?.textContent?.trim(),
    ).toBe('Censys');
    expect(textarea().placeholder).toContain('services.http.response.html_title:');

    await pick('Shodan');
    expect(textarea().placeholder).toContain('http.title:');
    expect(runButton()?.disabled).toBe(true);
    expect(page().textContent).toContain('≈ 1 query credit');

    await pick('VirusTotal');
    expect(textarea().placeholder).toContain('engines:');
    expect(page().textContent).toContain('≈ 1 API request');
    expect(page().querySelector('[role="status"]')?.textContent).toContain(
      'VirusTotal has no API key yet.',
    );
    await type('engines:asyncrat');
    expect(runButton()?.disabled).toBe(true);

    await pick('urlscan');
    expect(page().querySelector('[role="status"]')?.textContent ?? '').not.toContain(
      'not available yet',
    );
  });

  it('runs a Test search through the API and shows Results, quota used and Observables', async () => {
    await open();
    await pick('Shodan');
    await type('  http.title:"Danfoss" country:NL ');
    runButton()?.click();
    const request = await nextSearch();
    expect(request.request.url).toBe('/api/v1/connectors/shodan/test-search');
    expect(request.request.method).toBe('POST');
    expect(request.request.body).toEqual({ query: 'http.title:"Danfoss" country:NL' });
    expect(request.request.headers.get('Idempotency-Key')).toMatch(/^[0-9a-f-]{36}$/);
    await settle();
    expect(page().textContent).toContain('Running test search');
    expect(runButton()?.disabled).toBe(true);

    request.flush(SHODAN_RESULT);
    await settle();
    const result = page().querySelector('app-test-search-result') as HTMLElement;
    const text = result.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(text).toContain('1,234');
    expect(text).toContain('1 query credit');
    expect(text).toContain('IP 3');
    expect(text).not.toContain('Hash 0');
    expect(text).toContain(
      'First 2 of 1,234 Results from Shodan, with the Organization API key. Not saved',
    );
    const rows = [...result.querySelectorAll('tbody tr')].map((r) =>
      [...r.querySelectorAll('td')].map((td) => td.textContent?.trim()),
    );
    expect(rows).toEqual([
      ['198.51.100.7', '443/tcp · nginx · Danfoss AK-SM 800 · NL'],
      ['192.0.2.10', '8080/tcp · Login'],
    ]);
  });

  it("shows the platform's message when it rejects the query", async () => {
    await open();
    await pick('Shodan');
    await type('port:');
    textarea().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true }));
    (await nextSearch()).flush(
      {
        type: 'about:blank',
        title: 'Bad Request',
        status: 400,
        detail: 'Invalid search query',
        errors: [{ pointer: '/query', detail: 'Invalid search query' }],
      },
      { status: 400, statusText: 'Bad Request' },
    );
    await settle();
    expect(page().querySelector('[role="alert"]')?.textContent).toContain('Invalid search query');
  });

  it('blocks Test searches on a disabled Connector or one without a key', async () => {
    await open(withConnector('shodan', { enabled: false }));
    await pick('Shodan');
    await type('port:102');
    expect(page().querySelector('[role="status"]')?.textContent).toContain('Shodan is disabled');
    expect(runButton()?.disabled).toBe(true);
  });

  it('links to Create Query with the Connector and query prefilled', async () => {
    await open();
    await pick('Shodan');
    await type('port:102');
    const link = [...page().querySelectorAll<HTMLAnchorElement>('a')].find((a) =>
      a.textContent?.includes('Create Query'),
    );
    expect(link?.getAttribute('href')).toBe('/queries/new?connector=shodan&q=port:102');
  });
});
