import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { FacetFilter, type FacetOption } from './facet-filter';

@Component({
  imports: [FacetFilter],
  template: `<ui-facet-filter label="Connector" [options]="options" [(selected)]="selected" />`,
})
class Host {
  readonly options: FacetOption[] = [
    { value: 'shodan', label: 'Shodan', count: 7 },
    { value: 'censys', label: 'Censys', count: 4 },
  ];
  readonly selected = signal<readonly string[]>([]);
}

describe('FacetFilter', () => {
  const setup = async () => {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    const trigger = (fixture.nativeElement as HTMLElement).querySelector(
      'button',
    ) as HTMLButtonElement;
    const items = () => [
      ...document.querySelectorAll<HTMLButtonElement>('button[hlmDropdownMenuCheckbox]'),
    ];
    const open = async () => {
      trigger.click();
      await fixture.whenStable();
    };
    return { fixture, trigger, items, open };
  };

  it('labels the trigger and lists options with counts as unchecked menu checkboxes', async () => {
    const { trigger, items, open } = await setup();
    expect(trigger.textContent).toContain('Connector');
    expect(trigger.getAttribute('aria-label')).toBe('Connector filter');
    await open();
    expect(items().map((b) => b.querySelector('span')?.textContent?.trim())).toEqual([
      'Shodan',
      'Censys',
    ]);
    expect(items()[0].textContent).toContain('7');
    expect(items().map((b) => b.getAttribute('role'))).toEqual([
      'menuitemcheckbox',
      'menuitemcheckbox',
    ]);
    expect(items()[0].getAttribute('aria-checked')).toBe('false');
  });

  it('toggles options into the two-way selection and shows the count', async () => {
    const { fixture, trigger, items, open } = await setup();
    await open();
    items()[1].click();
    await fixture.whenStable();
    expect(fixture.componentInstance.selected()).toEqual(['censys']);
    expect(items()[1].getAttribute('aria-checked')).toBe('true');
    expect(trigger.getAttribute('aria-label')).toBe('Connector filter, 1 selected');
    expect(trigger.textContent).toContain('1');

    items()[1].click();
    await fixture.whenStable();
    expect(fixture.componentInstance.selected()).toEqual([]);
  });

  it('opens with the keyboard and clears the selection', async () => {
    const { fixture, trigger, items } = await setup();
    fixture.componentInstance.selected.set(['shodan', 'censys']);
    await fixture.whenStable();
    trigger.focus();
    trigger.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'ArrowDown', keyCode: 40, bubbles: true }),
    );
    await fixture.whenStable();
    expect(items()).toHaveLength(2);

    const clear = [
      ...document.querySelectorAll<HTMLButtonElement>('button[hlmDropdownMenuItem]'),
    ].find((b) => b.textContent?.includes('Clear connector filter'));
    clear?.click();
    await fixture.whenStable();
    expect(fixture.componentInstance.selected()).toEqual([]);
  });
});
