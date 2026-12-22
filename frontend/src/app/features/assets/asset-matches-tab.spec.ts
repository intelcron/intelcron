import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import type { ObservableAssetMatchList } from '../../data-access/asset-matches-api';
import { AssetMatchesTab, assetValueLabel } from './asset-matches-tab';

const ID = '019c1d6e-0000-7000-8000-0000000000a1';
const PAGE: ObservableAssetMatchList = {
  items: [
    {
      observableType: 'ip',
      observableValue: '192.0.2.10',
      asset: {
        id: '019c1d6e-0000-7000-8000-0000000000b1',
        type: 'ip',
        value: '192.0.2.10',
        organization: 'Acme DC',
        silenced: true,
      },
    },
    {
      observableType: 'ip',
      observableValue: '192.0.2.10',
      asset: {
        id: '019c1d6e-0000-7000-8000-0000000000b2',
        type: 'ip-range',
        value: '192.0.2.0-192.0.2.255',
        organization: 'Acme NL',
        silenced: false,
      },
    },
  ],
  page: 1,
  pageSize: 50,
  total: 2,
  assets: 3,
};

describe('AssetMatchesTab', () => {
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  async function render(scope: 'query' | 'view') {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    const fixture = TestBed.createComponent(AssetMatchesTab);
    fixture.componentRef.setInput('scope', scope);
    fixture.componentRef.setInput('id', ID);
    fixture.detectChanges();
    await tick();
    const http = TestBed.inject(HttpTestingController);
    const settle = async () => {
      for (let i = 0; i < 3; i++) {
        await tick();
        fixture.detectChanges();
      }
    };
    return { fixture, http, settle, el: fixture.nativeElement as HTMLElement };
  }

  it("lists a Query's matches: organization, Asset (a range as start - end, Silenced) and Observable", async () => {
    const { http, settle, el } = await render('query');
    const req = http.expectOne((r) => r.url.endsWith(`/queries/${ID}/asset-matches`));
    expect(req.request.params.get('page')).toBe('1');
    expect(req.request.params.get('pageSize')).toBe('50');
    req.flush(PAGE);
    await settle();
    const rows = [...el.querySelectorAll('tr[data-match]')].map((r) =>
      [...r.querySelectorAll('td')].map((td) =>
        [...td.querySelectorAll('span, button')].length
          ? [...td.querySelectorAll('span, button')]
              .filter((e) => !e.children.length)
              .map((e) => e.textContent?.trim())
              .join(' ')
          : td.textContent?.trim(),
      ),
    );
    expect(rows).toEqual([
      ['Acme DC', '192.0.2.10 IP Silenced', '192.0.2.10 IP'],
      ['Acme NL', '192.0.2.0 - 192.0.2.255 IP range', '192.0.2.10 IP'],
    ]);
    expect(el.textContent).toContain('2 matches');
    expect(el.querySelector('nav')).toBeNull();
  });

  it("opens a row's Observable in the side panel, from the row or its value button", async () => {
    const { fixture, http, settle, el } = await render('query');
    http.expectOne((r) => r.url.endsWith(`/queries/${ID}/asset-matches`)).flush(PAGE);
    await settle();
    const rows = el.querySelectorAll<HTMLElement>('tr[data-match]');
    expect(rows[0].querySelector('button')?.getAttribute('aria-label')).toBe(
      'Show details of 192.0.2.10',
    );
    rows[1].click();
    fixture.detectChanges();
    await settle();
    const req = http.expectOne((r) => r.url.endsWith('/observable-sightings'));
    expect(req.request.params.get('type')).toBe('ip');
    expect(req.request.params.get('value')).toBe('192.0.2.10');
    expect(rows[1].classList).toContain('bg-muted');
    expect(rows[0].classList).toContain('bg-muted');
  });

  it("reads a Unified view's matches and says when nothing matches or there are no Assets", async () => {
    const { http, settle, el } = await render('view');
    http
      .expectOne((r) => r.url.endsWith(`/unified-views/${ID}/asset-matches`))
      .flush({ ...PAGE, items: [], total: 0 });
    await settle();
    expect(el.querySelector('[data-empty]')?.textContent).toContain(
      'No Observable of this Unified view matches an Asset.',
    );
    expect(el.querySelector('ui-export-button button')?.hasAttribute('disabled')).toBe(true);
  });

  it('points to the Assets page when the Organization has no Assets', async () => {
    const { http, settle, el } = await render('query');
    http
      .expectOne((r) => r.url.endsWith(`/queries/${ID}/asset-matches`))
      .flush({ ...PAGE, items: [], total: 0, assets: 0 });
    await settle();
    expect(el.querySelector('[data-empty] a')?.getAttribute('href')).toBe('/assets');
  });

  it('shows a range with spaces around the dash', () => {
    expect(assetValueLabel('ip-range', '10.0.0.0-10.0.0.255')).toBe('10.0.0.0 - 10.0.0.255');
    expect(assetValueLabel('domain', 'acme-corp.example')).toBe('acme-corp.example');
  });
});
