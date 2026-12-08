import { HttpTestingController, type TestRequest } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import { provideSignedIn, type QueriesAnswers } from '../../testing/auth';
import { answerConnectors } from '../../testing/connectors';
import { S7_QUERY } from '../../testing/queries';
import { localUtcTime } from './local-utc-time';

describe('Create Query page', () => {
  let harness: RouterTestingHarness;
  const page = () =>
    (harness.routeNativeElement as HTMLElement).querySelector(
      'app-create-query-page',
    ) as HTMLElement;
  const byId = <T extends HTMLElement>(id: string) => page().querySelector<T>(`#${id}`) as T;
  /** Opens the Schedule dropdown and picks the option whose text starts with `label`. */
  async function chooseSchedule(label: string): Promise<void> {
    // The test DOM has no scrolling; the select scrolls its active option into view.
    Element.prototype.scrollIntoView ??= () => undefined;
    byId('query-schedule').click();
    await harness.fixture.whenStable();
    const option = [...document.querySelectorAll<HTMLElement>('[role="option"]')].find((o) =>
      o.textContent?.trim().startsWith(label),
    );
    if (!option) {
      throw new Error(`no Schedule option ${label}`);
    }
    option.click();
    await harness.fixture.whenStable();
  }
  const button = (text: string) =>
    [...page().querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === text,
    );
  const setValue = async (id: string, value: string) => {
    const el = byId<HTMLInputElement>(id);
    el.value = value;
    el.dispatchEvent(new Event('input'));
    await harness.fixture.whenStable();
  };

  const http = () => TestBed.inject(HttpTestingController);
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  /** Waits for a request the page sends after a click. */
  async function nextRequest(url: string, method: string) {
    for (let i = 0; i < 50; i++) {
      const found = http().match((r) => r.url.endsWith(url) && r.method === method);
      if (found.length) {
        return found[0];
      }
      await tick();
    }
    throw new Error(`no ${method} ${url}`);
  }

  async function open(url: string, answers: QueriesAnswers = {}): Promise<void> {
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn(undefined, answers)],
    });
    harness = await RouterTestingHarness.create(url);
    await answerConnectors();
    await harness.fixture.whenStable();
  }

  afterEach(() => TestBed.inject(HttpTestingController).verify());

  it('is prefilled from the URL (e.g. from Home)', async () => {
    await open('/queries/new?connector=censys&q=services.port%3A102');
    expect(byId<HTMLTextAreaElement>('query-string').value).toBe('services.port:102');
    expect(
      page().querySelector('app-connector-toggle [aria-pressed="true"]')?.textContent?.trim(),
    ).toBe('Censys');
  });

  it('updates the quota estimate with the Schedule and warns above 20% of the budget', async () => {
    await open('/queries/new');
    const estimate = () => page().querySelector('aside')?.textContent?.replace(/\s+/g, ' ') ?? '';
    const row = (term: string) =>
      [...page().querySelectorAll('aside dl > div')]
        .find((d) => d.querySelector('dt')?.textContent?.trim() === term)
        ?.querySelector('dd')
        ?.textContent?.trim();
    expect(row('Runs per month')).toBe('30');
    expect(estimate()).toContain('≈ 30 query credits');
    expect(estimate()).not.toContain('Consider a slower Schedule');

    expect(byId('query-schedule').textContent).toContain('Daily');
    expect(byId('query-schedule-hint').textContent?.trim()).toBe('≈ 30 Runs per month');
    await chooseSchedule('Every 30 minutes');
    expect(byId('query-schedule-hint').textContent).toContain('≈ 1,440 Runs per month');
    expect(estimate()).toContain('≈ 1,440 query credits');
    expect(estimate()).toContain('29% of your monthly budget');
    expect(estimate()).toContain('Consider a slower Schedule');

    await chooseSchedule('Weekly');
    expect(byId('query-schedule').textContent).toContain('Weekly');
    expect(byId('query-schedule-hint').textContent?.trim()).toBe('≈ 4 Runs per month');
  });

  it('validates name and query string, focusing the first problem', async () => {
    await open('/queries/new');
    button('Create Query')?.click();
    await harness.fixture.whenStable();
    expect(byId('query-name-error').textContent).toContain('Enter a name.');
    expect(byId('query-name').getAttribute('aria-invalid')).toBe('true');
    expect(document.activeElement?.id).toBe('query-name');

    await setValue('query-name', 'Danfoss (NL)');
    await setValue('query-string', 'http.title:"Danfoss');
    expect(byId('query-string-error').textContent).toContain('unbalanced double quote');
  });

  it('adds and removes Labels and confirms creation', async () => {
    await open('/queries/new?q=port%3A102');
    const labels = byId<HTMLInputElement>('query-labels');
    labels.value = 'OT,NL,';
    labels.dispatchEvent(new Event('input'));
    await harness.fixture.whenStable();
    const chips = () =>
      [...page().querySelectorAll('ul[aria-label="Selected Labels"] li')].map((li) =>
        li.textContent?.trim(),
      );
    expect(chips()).toEqual(['OT', 'NL']);
    labels.dispatchEvent(new KeyboardEvent('keydown', { key: 'Backspace' }));
    await harness.fixture.whenStable();
    expect(chips()).toEqual(['OT']);

    await setValue('query-name', 'S7 on port 102');
    await setValue('query-description', '  Siemens PLCs\n\nin NL  ');
    button('Create Query')?.click();
    const create = await nextRequest('/api/v1/queries', 'POST');
    expect(create.request.body).toEqual({
      name: 'S7 on port 102',
      description: 'Siemens PLCs\n\nin NL',
      connector: 'shodan',
      query: 'port:102',
      schedule: { kind: 'preset', value: 'daily' },
      trackedTypes: ['ip', 'port'],
      labels: ['OT'],
      folderId: null,
      status: 'active',
      maxResults: 100,
      confidence: 'medium',
      tlp: 'amber',
    });
    create.flush({ ...S7_QUERY, name: 'S7 on port 102' }, { status: 201, statusText: 'Created' });
    for (
      let i = 0;
      i < 100 && !TestBed.inject(Router).url.startsWith(`/queries/${S7_QUERY.id}`);
      i++
    ) {
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
    expect(TestBed.inject(Router).url).toBe(`/queries/${S7_QUERY.id}/overview`);
    http()
      .match((r) => r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}`))
      .forEach((r) => r.flush(S7_QUERY));
  });

  it('shows the server message when the Query is not accepted', async () => {
    await open('/queries/new?q=port%3A102');
    await setValue('query-name', 'x');
    button('Create Query')?.click();
    (await nextRequest('/api/v1/queries', 'POST')).flush(
      {
        type: 'about:blank',
        title: 'Bad Request',
        status: 400,
        detail: 'A name has at most 200 characters.',
        errors: [{ pointer: '/name', detail: 'A name has at most 200 characters.' }],
      },
      { status: 400, statusText: 'Bad Request' },
    );
    await tick();
    harness.fixture.detectChanges();
    expect(page().querySelector('[role="alert"]')?.textContent).toContain('at most 200 characters');
    expect(document.activeElement?.id).toBe('query-name');
  });

  it('accepts a custom CRON Schedule with validation, Runs per month and next Runs', async () => {
    await open('/queries/new');
    await chooseSchedule('Custom (CRON)');
    await setValue('query-cron', '*/2 * * *');
    expect(byId('query-cron-error').textContent).toContain('5 fields');

    await setValue('query-cron', '0 * * * *');
    expect(byId('query-schedule-hint').textContent).toContain('≈ 720 Runs per month · next:');
    const row = (term: string) =>
      [...page().querySelectorAll('aside dl > div')]
        .find((d) => d.querySelector('dt')?.textContent?.trim() === term)
        ?.querySelector('dd')
        ?.textContent?.trim();
    expect(row('Runs per month')).toBe('720');

    // With H the times are picked per Query when it is saved: no times before that.
    await setValue('query-cron', 'H H/4 * * *');
    expect(byId('query-schedule-hint').textContent?.trim()).toBe('≈ 180 Runs per month');
    await setValue('query-cron', '0 * * * *');

    await setValue('query-name', 'Hourly via CRON');
    await setValue('query-string', 'port:102');
    button('Create Query')?.click();
    const create = await nextRequest('/api/v1/queries', 'POST');
    expect(create.request.body.schedule).toEqual({ kind: 'cron', value: '0 * * * *' });
    create.flush(S7_QUERY, { status: 201, statusText: 'Created' });
    await tick();
    http()
      .match((r) => r.url.includes('/api/v1/queries/'))
      .forEach((r) => r.flush(S7_QUERY));
  });

  /**
   * Opens the edit page and answers GET /queries/{id} with S7_QUERY at version "7", and the preview of its spread
   * Schedule with its next Runs (returned, to check what was asked).
   */
  async function openEdit(): Promise<TestRequest> {
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn()],
    });
    harness = await RouterTestingHarness.create(`/queries/${S7_QUERY.id}/edit`);
    (await nextRequest(`/api/v1/queries/${S7_QUERY.id}`, 'GET')).flush(S7_QUERY, {
      headers: { ETag: '"7"' },
    });
    await answerConnectors();
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
    const preview = await nextRequest('/api/v1/schedules/preview', 'POST');
    preview.flush({
      runsPerMonth: 120,
      nextRuns: ['2026-12-08T02:37:00Z', '2026-12-08T08:37:00Z'],
      spread: true,
    });
    await tick();
    harness.fixture.detectChanges();
    return preview;
  }

  it("shows the edited Query's own next Runs for a spread Schedule", async () => {
    const preview = await openEdit();
    expect(preview.request.params.get('queryId')).toBe(S7_QUERY.id);
    expect(preview.request.body).toEqual({ kind: 'preset', value: 'every-6-hours' });
    expect(byId('query-schedule-hint').textContent).toContain(
      `≈ 120 Runs per month · next: ${localUtcTime('2026-12-08T02:37:00Z')} · ${localUtcTime('2026-12-08T08:37:00Z')}`,
    );
  });

  it('edits a Query: prefilled, Connector fixed, a note on a changed query string, PATCH with If-Match', async () => {
    await openEdit();
    expect(page().querySelector('h2')?.textContent?.trim()).toBe('Edit Query');
    expect(byId<HTMLInputElement>('query-name').value).toBe(S7_QUERY.name);
    expect(byId<HTMLTextAreaElement>('query-string').value).toBe(S7_QUERY.query);
    expect(byId<HTMLTextAreaElement>('query-description').value).toBe(S7_QUERY.description);
    expect(page().querySelector('app-connector-toggle')).toBeNull();
    expect(page().textContent).toContain('The Connector cannot change');
    expect(page().textContent).not.toContain('Changed query string');

    await setValue('query-string', 'port:102 country:DE');
    expect(page().textContent).toContain('Changed query string');
    await setValue('query-max-results', '300');
    button('High')?.click();
    await harness.fixture.whenStable();
    button('Save changes')?.click();
    const patch = await nextRequest(`/api/v1/queries/${S7_QUERY.id}`, 'PATCH');
    expect(patch.request.headers.get('If-Match')).toBe('"7"');
    expect(patch.request.body).toEqual({
      name: S7_QUERY.name,
      description: S7_QUERY.description,
      query: 'port:102 country:DE',
      schedule: { kind: 'preset', value: 'every-6-hours' },
      trackedTypes: ['ip', 'port'],
      labels: S7_QUERY.labels,
      folderId: S7_QUERY.folderId ?? '',
      status: 'active',
      maxResults: 300,
      confidence: 'high',
      tlp: 'amber',
    });
    patch.flush({ ...S7_QUERY, query: 'port:102 country:DE' }, { headers: { ETag: '"8"' } });
    for (let i = 0; i < 100 && !TestBed.inject(Router).url.endsWith('/overview'); i++) {
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
    expect(TestBed.inject(Router).url).toBe(`/queries/${S7_QUERY.id}/overview`);
    http()
      .match((r) => r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}`))
      .forEach((r) => r.flush(S7_QUERY));
  });

  it('says so when the Query was changed meanwhile (412)', async () => {
    await openEdit();
    button('Save changes')?.click();
    (await nextRequest(`/api/v1/queries/${S7_QUERY.id}`, 'PATCH')).flush(
      {
        type: 'about:blank',
        title: 'Precondition Failed',
        status: 412,
        detail: 'This Query was changed meanwhile. Reload to see the latest version.',
      },
      { status: 412, statusText: 'Precondition Failed' },
    );
    await tick();
    harness.fixture.detectChanges();
    expect(page().querySelector('[role="alert"]')?.textContent).toContain('changed meanwhile');
  });

  it('adds its Alert rules after the Query is created', async () => {
    const channel = {
      id: '019c1d6e-0000-7000-8000-0000000000c1',
      name: 'CTI alerts',
      kind: 'slack' as const,
      target: '#cti-alerts',
      createdAt: '2026-11-28T09:00:00Z',
      updatedAt: '2026-11-28T09:00:00Z',
    };
    await open('/queries/new?q=port%3A102', { channels: [channel] });
    await setValue('query-name', 'S7 on port 102');
    button('Add Alert rule')?.click();
    await harness.fixture.whenStable();
    [...document.querySelectorAll<HTMLButtonElement>('hlm-dialog-content button')]
      .find((b) => b.textContent?.trim() === 'Add Alert rule')
      ?.click();
    await harness.fixture.whenStable();
    expect(page().textContent).toContain('CTI alerts (Slack)');

    button('Create Query')?.click();
    (await nextRequest('/api/v1/queries', 'POST')).flush(S7_QUERY, {
      status: 201,
      statusText: 'Created',
    });
    const rule = await nextRequest(`/api/v1/queries/${S7_QUERY.id}/alert-rules`, 'POST');
    expect(rule.request.body).toEqual({
      type: 'new-hit',
      channelId: channel.id,
      enabled: true,
      newHitTypes: ['ip', 'port'],
    });
    rule.flush({}, { status: 201, statusText: 'Created' });
    for (let i = 0; i < 100 && !TestBed.inject(Router).url.endsWith('/overview'); i++) {
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
    expect(TestBed.inject(Router).url).toBe(`/queries/${S7_QUERY.id}/overview`);
    http()
      .match((r) => r.url.endsWith(`/api/v1/queries/${S7_QUERY.id}`))
      .forEach((r) => r.flush(S7_QUERY));
  });
});
