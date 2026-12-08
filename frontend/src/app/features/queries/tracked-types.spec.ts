import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import { getMockQueryDetail } from '../../mock/query-detail';
import { allMockQueries } from '../../mock/query-tree';
import {
  DEFAULT_TRACKED_TYPES,
  resetMockTrackedTypes,
  setTrackedTypes,
  trackedNew,
  trackedTypes,
} from '../../mock/tracked-types';
import { queryAlertRules, resetMockQueryAlertRules } from '../../mock/query-alert-rules';
import { newObservablesWithoutFp } from '../../mock/false-positives';
import { getMockUnifiedViewDetail, viewTrackedTypes } from '../../mock/unified-view';
import { provideSignedIn } from '../../testing/auth';
import { answerConnectors, answerKeyChecks } from '../../testing/connectors';

describe('Tracked Observable types (mock)', () => {
  beforeEach(() => resetMockTrackedTypes());
  afterEach(() => resetMockTrackedTypes());

  it('uses Connector defaults, with the Danfoss Shodan demo deviation', () => {
    expect(DEFAULT_TRACKED_TYPES).toEqual({
      shodan: ['ip', 'port'],
      censys: ['ip', 'port'],
      urlscan: ['domain', 'url'],
      virustotal: ['hash'],
    });
    expect(trackedTypes({ id: 'q-s7-shodan', connector: 'shodan' })).toEqual(['ip', 'port']);
    expect(trackedTypes({ id: 'q-danfoss-shodan', connector: 'shodan' })).toEqual([
      'ip',
      'port',
      'domain',
    ]);
  });

  it('splits each Run into new Observables per type that add up to all new Observables', () => {
    for (const { query } of allMockQueries()) {
      for (const run of getMockQueryDetail(query.id)?.runs ?? []) {
        expect(Object.values(run.newByType).reduce((n, v) => n + (v ?? 0), 0)).toBe(run.new);
        expect(trackedNew(run, trackedTypes(query))).toBeLessThanOrEqual(run.new);
      }
    }
  });

  it('counts the union of member tracked types in a Unified view', () => {
    const view = getMockUnifiedViewDetail('v-danfoss-nl');
    expect(view && viewTrackedTypes(view)).toEqual(['ip', 'port', 'domain']);
  });
});

describe('Tracked Observable types in the UI', () => {
  let harness: RouterTestingHarness;
  const el = () => harness.routeNativeElement as HTMLElement;
  const stable = () => harness.fixture.whenStable();
  const checked = (root: Element) =>
    [...root.querySelectorAll('app-tracked-types-field label')]
      .filter(
        (l) =>
          root
            .querySelector(`#${CSS.escape(l.getAttribute('for') ?? '')}`)
            ?.getAttribute('aria-checked') === 'true',
      )
      .map((l) => l.querySelector('span')?.textContent?.replace('· default', '').trim());

  async function open(url: string): Promise<void> {
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn()],
    });
    harness = await RouterTestingHarness.create(url);
    if (url.startsWith('/queries/new')) {
      await answerConnectors(); // Create Query loads the Connectors for Test search
      await answerKeyChecks(); // and checks the key for its quota estimate
    }
    await stable();
  }

  const resetAll = () => {
    resetMockTrackedTypes();
    resetMockQueryAlertRules();
  };
  beforeEach(resetAll);
  afterEach(resetAll);

  it('Create Query: defaults per Connector, explains the impact, keeps at least one type', async () => {
    await open('/queries/new?connector=urlscan');
    const page = el().querySelector('app-create-query-page') as HTMLElement;
    expect(checked(page)).toEqual(['Domain', 'URL']);
    const impact =
      page
        .querySelector('app-tracked-types-field [aria-live]')
        ?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(impact).toContain('"New Observables" counts only Domain, URL');
    expect(impact).toContain('New hit fires only for a new Domain or URL');
    expect(impact).toContain('recalculated over the whole history');

    // Switching Connector resets to its defaults while the user has not customised.
    [...page.querySelectorAll<HTMLButtonElement>('app-connector-toggle button')]
      .find((b) => b.textContent?.trim() === 'VirusTotal')
      ?.click();
    await answerKeyChecks();
    await stable();
    expect(checked(page)).toEqual(['Hash']);
    const lastCheckbox = page.querySelector<HTMLButtonElement>(
      `#${CSS.escape(page.querySelector('label[for$="-hash"]')?.getAttribute('for') ?? '')}`,
    );
    expect(lastCheckbox?.disabled).toBe(true);
  });

  it('Query page: badge, tracked-only counts and the Change dialog recalculate', async () => {
    await open('/queries/q-danfoss-shodan/overview');
    const badge = () =>
      [...el().querySelectorAll('ul[aria-label="Query properties"] li')].pop()?.textContent?.trim();
    expect(badge()).toBe('Tracked Observable types:IP, Port/service, Domain');
    const detail = getMockQueryDetail('q-danfoss-shodan');
    const lastRun = detail?.runs.find((r) => r.status === 'succeeded');
    const lastNewCard = [
      ...el().querySelectorAll('app-query-overview ui-stats[aria-label="Key numbers"] ui-stat'),
    ].find((c) => c.textContent?.includes('New Observables in last Run'));
    expect(lastNewCard?.querySelector('dd > span')?.textContent?.trim()).toBe(
      `+${lastRun && detail ? newObservablesWithoutFp(detail, ['ip', 'port', 'domain'])(lastRun) : 0}`,
    );

    el()
      .querySelector<HTMLButtonElement>('[aria-label="Change tracked Observable types"]')
      ?.click();
    await stable();
    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    (dialog.querySelector('label[for$="-domain"]') as HTMLElement).click();
    (dialog.querySelector('label[for$="-port"]') as HTMLElement).click();
    await stable();
    [...dialog.querySelectorAll<HTMLButtonElement>('button')]
      .find((b) => b.textContent?.trim() === 'Save')
      ?.click();
    await stable();
    expect(badge()).toBe('Tracked Observable types:IP');
    expect(lastNewCard?.querySelector('dd > span')?.textContent?.trim()).toBe(
      `+${lastRun && detail ? newObservablesWithoutFp(detail, ['ip'])(lastRun) : 0}`,
    );
  });

  it('Alerts tab: New hit fires on the tracked types and can be narrowed, never widened', async () => {
    await open('/queries/q-danfoss-shodan/alerts');
    const card = () => el().querySelector('app-alert-rules-card') as HTMLElement;
    const newHitRow = () => card().querySelector('li')?.textContent ?? '';
    expect(newHitRow()).toContain('A new IP, Port/service or Domain is seen');

    card().querySelector<HTMLButtonElement>('button[aria-label^="Edit New hit"]')?.click();
    await stable();
    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    const options = [...dialog.querySelectorAll('fieldset label')].map((l) =>
      l.textContent?.trim(),
    );
    expect(options).toEqual(['IP', 'Port/service', 'Domain']);
    (dialog.querySelector('label[for$="-nh-domain"]') as HTMLElement).click();
    await stable();
    [...dialog.querySelectorAll<HTMLButtonElement>('button')]
      .find((b) => b.textContent?.trim() === 'Save changes')
      ?.click();
    await stable();
    expect(queryAlertRules('q-danfoss-shodan')[0].newHitTypes).toEqual(['ip', 'port']);
    expect(newHitRow()).toContain('A new IP or Port/service is seen');

    setTrackedTypes('q-danfoss-shodan', ['ip']);
    await stable();
    expect(newHitRow()).toContain('A new IP is seen');
  });
});
