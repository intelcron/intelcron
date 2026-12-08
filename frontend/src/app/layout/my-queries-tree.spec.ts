import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../app.router';
import { routes } from '../app.routes';
import type { Me } from '../data-access/auth';
import { provideSignedIn, TEST_USER } from '../testing/auth';
import { FOLDER_OT, FOLDER_PLC, QUERY_TREE, S7_QUERY } from '../testing/queries';
import { HttpTestingController } from '@angular/common/http/testing';

describe('MyQueriesTree', () => {
  let harness: RouterTestingHarness;
  const tree = () => document.querySelector('app-my-queries-tree') as HTMLElement;
  const settle = async () => {
    await new Promise((resolve) => setTimeout(resolve));
    harness.fixture.detectChanges();
    await harness.fixture.whenStable();
  };
  const folderButton = (name: string) =>
    [...tree().querySelectorAll<HTMLButtonElement>('button[hlmCollapsibleTrigger]')].find(
      (b) => b.textContent?.trim() === name,
    );

  async function open(role: Me['role'] = 'admin'): Promise<void> {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role }, { queryTree: QUERY_TREE }),
      ],
    });
    harness = await RouterTestingHarness.create('/connectors');
    TestBed.inject(HttpTestingController)
      .match('/api/v1/connectors')
      .forEach((r) => r.flush({ items: [], keyStorage: false }));
    await settle();
  }

  it('shows the Organization-wide Folders; Queries without a Folder are left out', async () => {
    await open();
    expect(tree().textContent).toContain('Folders');
    expect(tree().textContent).not.toContain('My queries');
    const top = [...tree().querySelectorAll(':scope section > div > ul > li')].map((li) =>
      li.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(top.length).toBe(1);
    expect(top[0]).toContain(FOLDER_OT.name);
    expect(tree().textContent).not.toContain('Danfoss AK-SM');
  });

  it('expands nested Folders and opens a Query page', async () => {
    await open();
    expect(folderButton(FOLDER_OT.name)?.getAttribute('aria-expanded')).toBe('false');
    folderButton(FOLDER_OT.name)?.click();
    await settle();
    expect(folderButton(FOLDER_OT.name)?.getAttribute('aria-expanded')).toBe('true');
    folderButton(FOLDER_PLC.name)?.click();
    await settle();
    const link = tree().querySelector<HTMLAnchorElement>(`a[href="/queries/${S7_QUERY.id}"]`);
    expect(link?.getAttribute('aria-label')).toBe(`${S7_QUERY.name} (Shodan)`);
    link?.click();
    for (let i = 0; i < 500 && TestBed.inject(Router).url === '/connectors'; i++) {
      await new Promise((resolve) => setTimeout(resolve));
    }
    expect(TestBed.inject(Router).url).toBe(`/queries/${S7_QUERY.id}/overview`);
    TestBed.inject(HttpTestingController)
      .match((r) => r.url.endsWith(S7_QUERY.id))
      .forEach((r) => r.flush(S7_QUERY));
  });

  it('creates a Folder inside another one', async () => {
    await open();
    tree().querySelector<HTMLButtonElement>('button[aria-label="New folder"]')?.click();
    await settle();
    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    const name = dialog.querySelector('#new-folder-name') as HTMLInputElement;
    name.value = 'Siemens';
    name.dispatchEvent(new Event('input'));
    const parent = dialog.querySelector('#new-folder-parent') as HTMLSelectElement;
    parent.value = FOLDER_OT.id;
    parent.dispatchEvent(new Event('change'));
    await settle();
    dialog.querySelector('form')?.dispatchEvent(new Event('submit'));
    await new Promise((resolve) => setTimeout(resolve));
    const request = TestBed.inject(HttpTestingController).expectOne('/api/v1/folders');
    expect(request.request.body).toEqual({ name: 'Siemens', parentId: FOLDER_OT.id });
    request.flush({
      id: '019c1d6e-0000-7000-8000-0000000000f3',
      name: 'Siemens',
      parentId: FOLDER_OT.id,
    });
  });

  it('hides "New folder" from Viewers', async () => {
    await open('viewer');
    expect(tree().querySelector('button[aria-label="New folder"]')).toBeNull();
  });
});
