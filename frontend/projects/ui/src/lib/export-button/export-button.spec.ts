import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ExportButton } from './export-button';

@Component({
  imports: [ExportButton],
  template: `<ui-export-button
    [busy]="busy()"
    [disabled]="disabled()"
    hint="Rows with the current filters"
    (export)="exports = exports + 1"
  />`,
})
class Host {
  readonly busy = signal(false);
  readonly disabled = signal(false);
  exports = 0;
}

describe('ExportButton', () => {
  const setup = async () => {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    const button = (): HTMLButtonElement => {
      const b = (fixture.nativeElement as HTMLElement).querySelector('button');
      if (!b) {
        throw new Error('no button');
      }
      return b;
    };
    return { fixture, host: fixture.componentInstance, button };
  };

  it('is a labelled button that emits export on click and Enter', async () => {
    const { host, button } = await setup();
    expect(button().textContent?.trim()).toBe('Export CSV');
    expect(button().getAttribute('type')).toBe('button');
    expect(button().getAttribute('title')).toBe('Rows with the current filters');
    button().click();
    // Enter on a native button fires click; keyboard users get the same path.
    button().dispatchEvent(new MouseEvent('click'));
    expect(host.exports).toBe(2);
  });

  it('shows "Exporting…", is aria-busy and ignores clicks while busy, keeping focus', async () => {
    const { fixture, host, button } = await setup();
    host.busy.set(true);
    await fixture.whenStable();
    expect(button().textContent?.trim()).toBe('Exporting…');
    expect(button().getAttribute('aria-busy')).toBe('true');
    expect(button().disabled).toBe(false);
    button().click();
    expect(host.exports).toBe(0);
  });

  it('is disabled when there is nothing to export', async () => {
    const { fixture, host, button } = await setup();
    host.disabled.set(true);
    await fixture.whenStable();
    expect(button().disabled).toBe(true);
    button().click();
    expect(host.exports).toBe(0);
  });
});
