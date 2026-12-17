import { HttpTestingController } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { routerFeatures } from '../../app.router';
import { routes } from '../../app.routes';
import type { User, UserList } from '../../data-access/users-api';
import { provideSignedIn, TEST_USER } from '../../testing/auth';
import { answerOpenConnectorRequests } from '../../testing/connectors';

const ADA: User = {
  id: TEST_USER.id,
  email: TEST_USER.email,
  displayName: TEST_USER.displayName,
  role: 'admin',
  status: 'active',
  signInMethods: ['password'],
  createdAt: '2026-11-25T10:00:00Z',
};
const BOB: User = {
  id: '019c1d6e-0000-7000-8000-000000000002',
  email: 'bob@example.org',
  displayName: 'Bob Analyst',
  role: 'analyst',
  status: 'invited',
  signInMethods: [],
  createdAt: '2026-11-26T10:00:00Z',
};
const page = (items: User[]): UserList => ({ items, page: 1, pageSize: 50, total: items.length });

describe('Settings → Users', () => {
  let harness: RouterTestingHarness;
  const http = () => TestBed.inject(HttpTestingController);
  const el = () => harness.routeNativeElement as HTMLElement;
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  /** Renders without waiting for stability (whenStable would wait for the open requests). */
  const settle = async () => {
    await tick();
    harness.fixture.detectChanges();
    await tick();
    harness.fixture.detectChanges();
  };
  const stable = settle;
  /** Waits (a few ticks) for a request the page makes, e.g. after an action. */
  async function nextRequest(match: (r: { url: string; method: string }) => boolean) {
    for (let i = 0; i < 50; i++) {
      const found = http().match((r) => match({ url: r.url, method: r.method }));
      if (found.length) {
        return found[0];
      }
      await tick();
    }
    throw new Error('expected request was not made');
  }
  const button = (root: ParentNode, text: string) =>
    [...root.querySelectorAll<HTMLButtonElement>('button')].find((b) =>
      b.textContent?.trim().startsWith(text),
    );
  const dialog = () => document.querySelector('hlm-dialog-content') as HTMLElement | null;
  const type = async (input: HTMLInputElement, value: string) => {
    input.value = value;
    input.dispatchEvent(new Event('input'));
    await stable();
  };

  async function open(role: 'admin' | 'viewer' = 'admin', url = '/settings/users'): Promise<void> {
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, ...routerFeatures),
        ...provideSignedIn({ ...TEST_USER, role }),
      ],
    });
    harness = await RouterTestingHarness.create(url);
    harness.fixture.detectChanges();
  }

  async function flushList(items: User[]): Promise<void> {
    (await nextRequest((r) => r.url.endsWith('/api/v1/users') && r.method === 'GET')).flush(
      page(items),
    );
    await settle();
  }

  async function openMenu(name: string): Promise<void> {
    el().querySelector<HTMLButtonElement>(`button[aria-label="Actions for ${name}"]`)?.click();
    await settle();
  }

  afterEach(() => {
    answerOpenConnectorRequests(); // Home (where non-Admins land) loads the Connectors
    http().verify();
    document.querySelectorAll('.cdk-overlay-container').forEach((n) => n.remove());
  });

  it('sends non-Admins to Home', async () => {
    await open('viewer');
    expect(TestBed.inject(Router).url).toBe('/');
  });

  it('lists users with role, status and who you are', async () => {
    await open();
    expect(el().textContent).toContain('Loading users');
    const request = await nextRequest((r) => r.url.endsWith('/api/v1/users'));
    expect(request.request.params.get('page')).toBe('1');
    expect(request.request.params.get('pageSize')).toBe('50');
    request.flush(page([ADA, BOB]));
    await settle();
    const rows = [...el().querySelectorAll('tbody tr')].map((r) =>
      r.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(rows[0]).toContain('Jane Doe (you)');
    expect(rows[0]).toContain('Admin');
    expect(rows[0]).toContain('Active');
    expect(rows[1]).toContain('Bob Analyst');
    expect(rows[1]).toContain('bob@example.org');
    expect(rows[1]).toContain('Invited');
    expect(rows[0]).toContain('Password');
    expect(rows[1]).toContain('Not yet');
  });

  it('reads the page from the URL and writes it there on Next', async () => {
    await open('admin', '/settings/users?page=2');
    const second = await nextRequest((r) => r.url.endsWith('/api/v1/users'));
    expect(second.request.params.get('page')).toBe('2');
    second.flush({ items: [BOB], page: 2, pageSize: 50, total: 120 });
    await settle();
    expect(el().textContent).toContain('51–51 of 120 users');
    button(el(), 'Next')?.click();
    const third = await nextRequest((r) => r.url.endsWith('/api/v1/users'));
    expect(third.request.params.get('page')).toBe('3');
    expect(TestBed.inject(Router).url).toBe('/settings/users?page=3');
    third.flush({ items: [ADA], page: 3, pageSize: 50, total: 120 });
    await settle();
  });

  it('invites a user and shows the one-time link once', async () => {
    await open();
    await flushList([ADA]);
    button(el(), 'Invite user')?.click();
    await settle();
    await type(dialog()?.querySelector('#invite-email') as HTMLInputElement, 'bob@example.org');
    await type(dialog()?.querySelector('#invite-name') as HTMLInputElement, 'Bob Analyst');
    dialog()?.querySelector('form')?.dispatchEvent(new Event('submit'));
    await settle();

    const post = await nextRequest((r) => r.url.endsWith('/api/v1/users') && r.method === 'POST');
    expect(post.request.body).toEqual({
      email: 'bob@example.org',
      displayName: 'Bob Analyst',
      role: 'analyst',
    });
    post.flush(
      {
        user: BOB,
        setupLink: {
          url: 'https://intelcron.example.org/setup-password#token=abc',
          purpose: 'invite',
          expiresAt: '2026-12-04T10:00:00Z',
        },
      },
      { status: 201, statusText: 'Created' },
    );
    await settle();
    await flushList([ADA, BOB]);

    expect(el().querySelector('[role="status"]')?.textContent).toContain(
      'Bob Analyst is invited as Analyst.',
    );
    const link = dialog()?.querySelector<HTMLInputElement>('#setup-link-url');
    expect(link?.value).toBe('https://intelcron.example.org/setup-password#token=abc');
    expect(dialog()?.textContent).toContain('Invitation link for Bob Analyst');
  });

  it('shows a taken email on the email field', async () => {
    await open();
    await flushList([ADA]);
    button(el(), 'Invite user')?.click();
    await settle();
    await type(dialog()?.querySelector('#invite-email') as HTMLInputElement, 'jdoe@example.com');
    dialog()?.querySelector('form')?.dispatchEvent(new Event('submit'));
    await settle();
    (await nextRequest((r) => r.method === 'POST')).flush(
      {
        type: 'about:blank',
        title: 'Conflict',
        status: 409,
        detail: 'a user with this email already exists',
      },
      { status: 409, statusText: 'Conflict' },
    );
    await settle();
    expect(dialog()?.querySelector('#invite-email-error')?.textContent).toContain('already exists');
    expect(dialog()?.querySelector('#invite-email')?.getAttribute('aria-invalid')).toBe('true');
  });

  it('changes a role, and keeps the dialog open with the reason when the last Admin would go', async () => {
    await open();
    await flushList([ADA, BOB]);

    await openMenu('Bob Analyst');
    button(document, 'Change role')?.click();
    await settle();
    dialog()
      ?.querySelector<HTMLInputElement>('input[value="viewer"]')
      ?.dispatchEvent(new Event('change'));
    await stable();
    dialog()?.querySelector('form')?.dispatchEvent(new Event('submit'));
    await settle();
    const patch = await nextRequest((r) => r.url.endsWith(`/api/v1/users/${BOB.id}`));
    expect(patch.request.method).toBe('PATCH');
    expect(patch.request.body).toEqual({ role: 'viewer' });
    patch.flush({ ...BOB, role: 'viewer' });
    await settle();
    await flushList([ADA, { ...BOB, role: 'viewer' }]);
    expect(el().querySelector('[role="status"]')?.textContent).toContain(
      'Bob Analyst is now Viewer.',
    );

    await openMenu('Jane Doe');
    button(document, 'Change role')?.click();
    await settle();
    expect(dialog()?.textContent).toContain('This is your own account');
    dialog()
      ?.querySelector<HTMLInputElement>('input[value="analyst"]')
      ?.dispatchEvent(new Event('change'));
    await stable();
    dialog()?.querySelector('form')?.dispatchEvent(new Event('submit'));
    await settle();
    (await nextRequest((r) => r.url.endsWith(`/api/v1/users/${ADA.id}`))).flush(
      {
        type: 'about:blank',
        title: 'Conflict',
        status: 409,
        detail: 'at least one active Admin must remain',
      },
      { status: 409, statusText: 'Conflict' },
    );
    await settle();
    expect(dialog()?.querySelector('[role="alert"]')?.textContent).toContain(
      'at least one active Admin must remain',
    );
  });

  it('makes a password reset link for an active user', async () => {
    await open();
    await flushList([ADA, { ...BOB, status: 'active' }]);
    await openMenu('Bob Analyst');
    button(document, 'Reset password')?.click();
    await settle();
    (
      await nextRequest(
        (r) =>
          r.url.endsWith(`/api/v1/users/${BOB.id}/password-setup-links`) && r.method === 'POST',
      )
    ).flush(
      {
        url: 'https://intelcron.example.org/setup-password#token=xyz',
        purpose: 'reset',
        expiresAt: '2026-11-28T10:00:00Z',
      },
      { status: 201, statusText: 'Created' },
    );
    await settle();
    expect(dialog()?.textContent).toContain('Password reset link for Bob Analyst');
    expect(dialog()?.textContent).toContain('Their earlier links stop working.');
  });

  it('deactivates after confirmation and offers to reactivate', async () => {
    await open();
    await flushList([ADA, { ...BOB, status: 'active' }]);
    await openMenu('Bob Analyst');
    button(document, 'Deactivate')?.click();
    await settle();
    expect(dialog()?.textContent).toContain('Deactivate Bob Analyst?');
    button(dialog() as HTMLElement, 'Deactivate')?.click();
    await settle();
    const patch = await nextRequest((r) => r.url.endsWith(`/api/v1/users/${BOB.id}`));
    expect(patch.request.body).toEqual({ active: false });
    patch.flush({ ...BOB, status: 'deactivated' });
    await settle();
    await flushList([ADA, { ...BOB, status: 'deactivated' }]);
    expect(el().textContent).toContain('Deactivated');

    await openMenu('Bob Analyst');
    expect(button(document, 'Change role')).toBeUndefined();
    button(document, 'Reactivate')?.click();
    await settle();
    expect(
      (await nextRequest((r) => r.url.endsWith(`/api/v1/users/${BOB.id}`))).request.body,
    ).toEqual({ active: true });
  });
});
