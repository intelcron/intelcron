import { Component, signal } from '@angular/core';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { provideSignedIn } from '../../testing/auth';
import { ViewFromQuestionDialog } from './view-from-question-dialog';

/** Opens the dialog on its own: no page has a button for it now (docs/BACKLOG.md). */
@Component({
  imports: [ViewFromQuestionDialog],
  template: `<app-view-from-question-dialog [(open)]="open" />`,
})
class Host {
  readonly open = signal(true);
}

/** PROTOTYPE: smoke test of "Create a Unified view from a question" (mock suggestions). */
describe('Create a Unified view from a question (prototype)', () => {
  let fixture: ComponentFixture<Host>;
  const dialog = () => document.querySelector<HTMLElement>('[data-testid="view-from-question"]');
  const button = (root: ParentNode | null | undefined, label: string) =>
    [...(root?.querySelectorAll<HTMLButtonElement>('button') ?? [])].find((b) =>
      b.textContent?.replace(/\s+/g, ' ').trim().startsWith(label),
    );
  const settle = async (ms = 0) => {
    await new Promise((resolve) => setTimeout(resolve, ms));
    for (let i = 0; i < 5; i++) {
      await new Promise((resolve) => setTimeout(resolve));
      fixture.detectChanges();
    }
  };
  const card = (connector: string) =>
    dialog()?.querySelector<HTMLElement>(`[data-connector="${connector}"]`);

  it('suggests a Query per Connector, lets you review, refine and create', async () => {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), ...provideSignedIn()],
    });
    const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    fixture = TestBed.createComponent(Host);
    await settle();

    // Ask: an example fills the question.
    button(dialog(), 'Danfoss refrigeration controllers')?.click();
    await settle();
    expect(dialog()?.querySelector<HTMLTextAreaElement>('#question')?.value).toContain('Danfoss');
    button(dialog(), 'Suggest Queries')?.click();
    await settle();
    expect(dialog()?.textContent).toContain('Translating your question');

    // Review: one card per Connector.
    await settle(1500);
    const shodan = card('shodan')?.querySelector('textarea')?.value;
    expect(shodan).toBe('"Danfoss" country:NL');
    expect(card('censys')?.textContent).toContain('Cost estimate not available yet');
    expect(card('urlscan')?.textContent).toContain('Off by default');
    expect(card('virustotal')?.textContent).toContain('Not available');
    expect(dialog()?.textContent?.replace(/\s+/g, ' ')).toContain(
      'Creates 2 Queries and 1 Unified view',
    );

    // At least two Queries: switching Censys off blocks creating.
    card('censys')?.querySelector<HTMLButtonElement>('button[role="switch"]')?.click();
    await settle();
    expect(dialog()?.textContent).toContain('needs at least 2 Queries');
    expect(button(dialog(), 'Create 1 Queries')?.disabled).toBe(true);

    // Refine: a port is added to the Shodan query, the rest is suggested again.
    const refine = dialog()?.querySelector<HTMLInputElement>('#refine');
    if (refine) {
      refine.value = 'only port 102';
      refine.dispatchEvent(new Event('input'));
    }
    await settle();
    button(dialog(), 'Refine')?.click();
    await settle(1500);
    expect(card('shodan')?.querySelector('textarea')?.value).toBe('"Danfoss" country:NL port:102');

    // Create: opens an example Unified view (nothing is saved).
    button(dialog(), 'Create 2 Queries')?.click();
    await settle(1100);
    expect(navigate).toHaveBeenCalledWith(['/unified-views', 'v-danfoss-nl']);
  }, 15000);
});
