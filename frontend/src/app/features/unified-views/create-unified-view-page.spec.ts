import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { Query } from '../../data-access/queries-api';
import { provideSignedIn, TEST_USER } from '../../testing/auth';
import { DANFOSS_QUERY, OT_VIEW, QUERY_TREE, queryList, S7_QUERY } from '../../testing/queries';

describe('Create Unified view page', () => {
  let harness: RouterTestingHarness;
  const root = () => harness.routeNativeElement as HTMLElement;
  const text = () => root().textContent?.replace(/\s+/g, ' ') ?? '';
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  const settle = async () => {
    for (let i = 0; i < 5; i++) {
      await tick();
      harness.fixture.detectChanges();
    }
  };
  const pick = async (name: string) => {
    [...root().querySelectorAll<HTMLLabelElement>('app-query-picker label')]
      .find((l) => l.textContent?.includes(name))
      ?.click();
    await settle();
  };
  const submit = async () => {
    [...root().querySelectorAll<HTMLButtonElement>('button[type="submit"]')]
      .find((b) => b.textContent?.includes('Create Unified view'))
      ?.click();
    await settle();
  };
  const setName = async (value: string) => {
    const input = root().querySelector<HTMLInputElement>('#view-name');
    if (input) {
      input.value = value;
      input.dispatchEvent(new Event('input'));
    }
    await settle();
  };

  async function open(
    url = '/unified-views/new',
    items: Query[] = [S7_QUERY, DANFOSS_QUERY],
    role = TEST_USER.role,
  ) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn(
          { ...TEST_USER, role },
          { queryList: queryList(items), queryTree: QUERY_TREE },
        ),
      ],
    });
    harness = await RouterTestingHarness.create(url);
    await settle();
  }

  it('creates a view from a name, two Queries and a summary, then opens it', async () => {
    await open();
    expect(text()).toContain('S7comm on port 102 (NL)');
    await setName(' OT in NL ');
    const description = root().querySelector<HTMLTextAreaElement>('#view-description');
    if (description) {
      description.value = ' Plants\nin NL ';
      description.dispatchEvent(new Event('input'));
    }
    await pick('S7comm on port 102');
    await pick('Danfoss AK-SM');
    const summary = root().querySelector('aside')?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(summary).toMatch(/Queries\s*2/);
    expect(summary).toContain('Shodan');
    expect(summary).toContain('IP, Port/service');
    expect(summary).toContain('costs no quota');

    await submit();
    const http = TestBed.inject(HttpTestingController);
    const post = http.expectOne(
      (r) => r.method === 'POST' && r.url.endsWith('/api/v1/unified-views'),
    );
    expect(post.request.body).toEqual({
      name: 'OT in NL',
      description: 'Plants\nin NL',
      queryIds: [S7_QUERY.id, DANFOSS_QUERY.id],
      folderId: null,
    });
    post.flush(OT_VIEW, { status: 201, statusText: 'Created' });
    const router = TestBed.inject(Router);
    for (let i = 0; i < 50 && !router.url.includes(OT_VIEW.id); i++) {
      await tick();
    }
    expect(router.url).toContain(`/unified-views/${OT_VIEW.id}`);
  });

  it('asks for a name and at least two Queries before sending', async () => {
    await open();
    await pick('S7comm on port 102');
    await submit();
    expect(text()).toContain('Enter a name.');
    expect(text()).toContain('Pick at least 2 Queries.');
    TestBed.inject(HttpTestingController).expectNone((r) => r.method === 'POST');
  });

  it('shows the server’s field error at the Queries', async () => {
    await open();
    await setName('OT');
    await pick('S7comm on port 102');
    await pick('Danfoss AK-SM');
    await submit();
    TestBed.inject(HttpTestingController)
      .expectOne((r) => r.method === 'POST')
      .flush(
        {
          title: 'Bad Request',
          status: 400,
          errors: [
            { pointer: '/queryIds', detail: 'Some of these Queries do not exist (anymore).' },
          ],
        },
        { status: 400, statusText: 'Bad Request' },
      );
    await settle();
    expect(root().querySelector('#view-members-error')?.textContent).toContain(
      'do not exist (anymore)',
    );
  });

  it('warns (does not block) when a Query shares no Tracked Observable type with the others', async () => {
    const hashes: Query = {
      ...DANFOSS_QUERY,
      id: '019c1d6e-0000-7000-8000-0000000000b9',
      name: 'Hashes',
      connector: 'virustotal',
      trackedTypes: ['hash'],
    };
    await open('/unified-views/new', [S7_QUERY, hashes]);
    await pick('S7comm on port 102');
    await pick('Hashes');
    expect(text()).toContain('“Hashes” shares no Tracked Observable type');
    expect(text()).toContain('“S7comm on port 102 (NL)” shares no Tracked Observable type');
  });

  it('starts with the Query from ?query= picked', async () => {
    await open(`/unified-views/new?query=${DANFOSS_QUERY.id}`);
    expect(root().querySelector('aside')?.textContent?.replace(/\s+/g, ' ')).toMatch(/Queries\s*1/);
  });
});
