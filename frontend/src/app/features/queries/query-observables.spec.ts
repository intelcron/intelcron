import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import { getMockQueryDetail } from '../../mock/query-detail';
import { resetMockTrackedTypes } from '../../mock/tracked-types';
import { allFalsePositiveMarks, resetMockFalsePositives } from '../../mock/false-positives';
import { provideSignedIn } from '../../testing/auth';

describe('Query Observables tab', () => {
  let harness: RouterTestingHarness;
  const tab = () =>
    (harness.routeNativeElement as HTMLElement).querySelector(
      'app-query-observables',
    ) as HTMLElement;
  const stable = () => harness.fixture.whenStable();
  const rows = () => [...tab().querySelectorAll('tbody tr')];
  const cell = (row: Element, index: number) =>
    row.querySelectorAll('td')[index]?.textContent?.trim() ?? '';
  const button = (text: string) =>
    [...tab().querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === text,
    );
  const description = () =>
    tab().querySelector('[hlmCardDescription]')?.textContent?.replace(/\s+/g, ' ').trim();
  const url = () => TestBed.inject(Router).url;

  const detail = getMockQueryDetail('q-danfoss-shodan');
  const observables = detail?.observables ?? [];
  const runs = detail?.runs.length ?? 0;
  // Danfoss on Shodan tracks IP, Port/service and Domain (seeded deviation).
  const trackedCount = observables.filter((i) => ['ip', 'port', 'domain'].includes(i.type)).length;

  async function open(path: string): Promise<void> {
    TestBed.configureTestingModule({
      providers: [provideRouter(routes, ...routerFeatures), ...provideSignedIn()],
    });
    harness = await RouterTestingHarness.create(path);
    await stable();
  }

  beforeEach(() => {
    resetMockTrackedTypes();
    resetMockFalsePositives();
  });

  it('defaults to tracked Observables only and can show all', async () => {
    await open('/queries/q-danfoss-shodan/observables');
    expect(button('Show tracked only')?.getAttribute('aria-pressed')).toBe('true');
    expect(description()).toContain(
      `${trackedCount - 3} of ${observables.length} Observables from ${runs} Runs · 3 false positives hidden`,
    );
    expect(tab().querySelector('#observables-tracked-hint')?.textContent).toMatch(
      /^Tracked: IP, Port\/service,? (and )?Domain$/,
    );
    expect(tab().textContent).not.toContain('All extracted types are listed');

    button('Show all Observables')?.click();
    await stable();
    expect(url()).toContain('show=all');
    expect(description()).toContain(
      `${observables.length - 3} of ${observables.length} Observables from ${runs} Runs`,
    );
    expect(rows().some((r) => cell(r, 2).startsWith('ASN'))).toBe(true);
    expect(tab().querySelectorAll('tbody td:nth-child(3) span').length).toBeGreaterThan(25);
  });

  it('pages 25 Observables at a time', async () => {
    await open('/queries/q-danfoss-shodan/observables?show=all&fp=include');
    expect(rows()).toHaveLength(25);
    expect(tab().querySelector('nav[aria-label="Observable pages"] p')?.textContent?.trim()).toBe(
      `1–25 of ${observables.length}`,
    );
    button('Next')?.click();
    await stable();
    expect(url()).toContain('page=2');
    expect(rows()).toHaveLength(observables.length - 25);
    expect(button('Next')?.disabled).toBe(true);
  });

  it('sorts by a column header, keeping the sort in the URL', async () => {
    await open('/queries/q-danfoss-shodan/observables?show=all&fp=include');
    const sortButton = [...tab().querySelectorAll<HTMLButtonElement>('th button')].find(
      (b) => b.textContent?.trim() === 'Times seen',
    );
    sortButton?.click();
    await stable();
    expect(url()).toContain('sort=timesSeen.desc');
    const max = Math.max(...observables.map((i) => i.timesSeen));
    expect(cell(rows()[0], 5)).toBe(max.toLocaleString('en'));
    expect(sortButton?.closest('th')?.getAttribute('aria-sort')).toBe('descending');
  });

  it('filters by Type and search through the URL (the Filters dialog writes these), with Clear filters', async () => {
    await open('/queries/q-danfoss-shodan/observables?type=domain&fp=include');
    const domains = observables.filter((i) => i.type === 'domain');
    expect(rows()).toHaveLength(domains.length);
    const filters = [...tab().querySelectorAll('button')].find((b) =>
      b.textContent?.trim().startsWith('Filters'),
    );
    expect(filters?.getAttribute('aria-label')).toBe('Filters, 2 active');

    await harness.navigateByUrl(
      `/queries/q-danfoss-shodan/observables?q=${encodeURIComponent('zz-no-match')}`,
    );
    await stable();
    expect(tab().textContent).toContain('No Observables match these filters.');
    button('Clear filters')?.click();
    await stable();
    expect(rows()).toHaveLength(25);
  });

  it('has an Export button (prototype placeholder)', async () => {
    await open('/queries/q-danfoss-shodan/observables');
    expect(button('Export')).toBeTruthy();
  });

  it('hides false positives by default, with a count and Include / Only filters', async () => {
    await open('/queries/q-danfoss-shodan/observables?sort=lastSeen.desc');
    expect(description()).toContain('3 false positives hidden');
    expect(tab().querySelectorAll('[data-false-positive]')).toHaveLength(0);

    button('Show')?.click();
    await stable();
    expect(url()).toContain('fp=include');
    expect(tab().querySelectorAll('[data-false-positive]')).toHaveLength(3);

    await harness.navigateByUrl('/queries/q-danfoss-shodan/observables?fp=only');
    await stable();
    expect(rows()).toHaveLength(3);
    const badges = [...tab().querySelectorAll('[data-false-positive] button')].map((b) =>
      b.textContent?.trim(),
    );
    expect(badges).toContain('False positive · all Queries');
    expect(badges.filter((b) => b === 'False positive')).toHaveLength(2);
  });

  it('marks selected Observables as false positive through the dialog, and unmarks them', async () => {
    await open('/queries/q-danfoss-shodan/observables');
    const first = rows()[0];
    const value = cell(first, 1);
    (first.querySelector('[role="checkbox"]') as HTMLElement).click();
    await stable();
    expect(tab().querySelector('[aria-label="Selected Observables"]')?.textContent).toContain(
      '1 selected',
    );

    button('Mark as false positive')?.click();
    await stable();
    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    expect(dialog.querySelector('h3')?.textContent).toContain(
      'Mark 1 Observable as false positive',
    );
    [...dialog.querySelectorAll<HTMLButtonElement>('button')]
      .find((b) => b.textContent?.trim() === 'Honeypot / sinkhole')
      ?.click();
    (dialog.querySelector('label[for$="-org"]') as HTMLElement).click();
    await stable();
    [...dialog.querySelectorAll<HTMLButtonElement>('button')]
      .find((b) => b.textContent?.trim() === 'Mark as false positive')
      ?.click();
    await stable();

    expect(
      allFalsePositiveMarks().some(
        (m) => m.scope === 'org' && m.reason === 'honeypot' && m.key.endsWith(value.toLowerCase()),
      ),
    ).toBe(true);
    expect(description()).toContain('4 false positives hidden');
    expect(rows().map((r) => cell(r, 1))).not.toContain(value);

    await harness.navigateByUrl('/queries/q-danfoss-shodan/observables?fp=only');
    await stable();
    const row = rows().find((r) => cell(r, 1).startsWith(value)) as Element;
    (row.querySelector('[role="checkbox"]') as HTMLElement).click();
    await stable();
    button('Unmark 1')?.click();
    await stable();
    expect(rows()).toHaveLength(3);
  });

  it('selects every Observable on the page from the header checkbox', async () => {
    await open('/queries/q-danfoss-shodan/observables');
    (tab().querySelector('th [role="checkbox"]') as HTMLElement).click();
    await stable();
    expect(tab().querySelector('[aria-label="Selected Observables"]')?.textContent).toContain(
      '25 selected',
    );
  });
});
