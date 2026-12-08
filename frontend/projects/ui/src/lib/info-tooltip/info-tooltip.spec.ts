import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { InfoTooltip } from './info-tooltip';

@Component({
  imports: [InfoTooltip],
  template: `<ui-info-tooltip [text]="text()" label="Details" />`,
})
class Host {
  readonly text = signal<string | null>('Page 3 failed: 503 Service Unavailable');
}

describe('InfoTooltip', () => {
  const setup = async (text: string | null) => {
    const fixture = TestBed.createComponent(Host);
    fixture.componentInstance.text.set(text);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    return { fixture, button: () => el.querySelector('button') };
  };

  // The tooltip opens after its (zero) show delay, a timer.
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  const tooltip = () => document.querySelector('[role="tooltip"]');

  afterEach(() => {
    tooltip()?.remove();
  });

  it('renders nothing without text', async () => {
    const { button } = await setup(null);
    expect(button()).toBeNull();
  });

  it('is a labelled button whose tooltip opens on keyboard focus and describes it', async () => {
    const { fixture, button } = await setup('Page 3 failed: 503 Service Unavailable');
    const b = button();
    expect(b?.getAttribute('aria-label')).toBe('Details');
    expect(b?.getAttribute('type')).toBe('button');

    b?.dispatchEvent(new FocusEvent('focus'));
    await tick();
    await fixture.whenStable();
    const tip = tooltip();
    expect(tip?.textContent).toContain('Page 3 failed: 503 Service Unavailable');
    expect(b?.getAttribute('aria-describedby')).toBe(tip?.id);
  });

  it('opens on mouse hover', async () => {
    const { fixture, button } = await setup('Rate limited by the platform');
    button()?.dispatchEvent(new PointerEvent('pointerenter', { pointerType: 'mouse' }));
    await tick();
    await fixture.whenStable();
    expect(tooltip()?.textContent).toContain('Rate limited by the platform');
  });

  it('closes on Escape (dismissible, WCAG 1.4.13)', async () => {
    const { fixture, button } = await setup('Timed out');
    button()?.dispatchEvent(new FocusEvent('focus'));
    await tick();
    await fixture.whenStable();
    expect(tooltip()).not.toBeNull();
    expect(tooltip()?.getAttribute('data-state')).not.toBe('closed');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await tick();
    await fixture.whenStable();
    expect(tooltip() === null || tooltip()?.getAttribute('data-state') === 'closed').toBe(true);
  });
});
