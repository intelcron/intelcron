import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { StatImports, type StatTone } from './stat';

@Component({
  imports: [StatImports],
  template: `
    <ui-stats label="Key numbers">
      <ui-stat label="Total Observables" value="1,234">across 60 Runs</ui-stat>
      <ui-stat label="New Observables" [value]="'+' + 3" [tone]="tone()" />
    </ui-stats>
  `,
})
class Host {
  readonly tone = signal<StatTone>('default');
}

describe('Stat', () => {
  const setup = async () => {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    return { fixture, el, items: () => [...el.querySelectorAll('ui-stats ui-stat')] };
  };

  it('renders a labelled group; each item is a dl with the label as dt and value plus detail as dd', async () => {
    const { el, items } = await setup();
    const group = el.querySelector('ui-stats');
    expect(group?.getAttribute('role')).toBe('group');
    expect(group?.getAttribute('aria-label')).toBe('Key numbers');
    expect(items()).toHaveLength(2);
    expect(items()[0].querySelector('dt')?.textContent?.trim()).toBe('Total Observables');
    const dd = items()[0].querySelector('dd');
    expect(dd?.textContent).toContain('1,234');
    expect(dd?.textContent).toContain('across 60 Runs');
  });

  it('colours the value by tone', async () => {
    const { fixture, items } = await setup();
    const value = () => items()[1].querySelector('dd > span') as HTMLElement;
    expect(value().className).not.toContain('text-success');
    fixture.componentInstance.tone.set('success');
    await fixture.whenStable();
    expect(value().className).toContain('text-success');
    expect(value().textContent?.trim()).toBe('+3');
  });
});
