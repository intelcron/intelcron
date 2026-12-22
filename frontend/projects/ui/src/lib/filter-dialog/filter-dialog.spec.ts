import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { FilterDialog, type FilterDialogResult, type FilterField } from './filter-dialog';

@Component({
  imports: [FilterDialog],
  template: `<ui-filter-dialog
    [fields]="fields"
    [values]="values"
    [search]="search"
    [searchEnabled]="true"
    (applied)="results.push($event)"
  />`,
})
class Host {
  readonly fields: FilterField[] = [
    {
      key: 'connector',
      label: 'Connector',
      options: [
        { value: 'shodan', label: 'Shodan', count: 7 },
        { value: 'censys', label: 'Censys', count: 4 },
      ],
    },
    { key: 'author', label: 'Author', options: [{ value: 'jdoe', label: 'Jane Doe' }] },
  ];
  values: Record<string, string[]> = { connector: ['censys'] };
  search = '';
  readonly results: FilterDialogResult[] = [];
}

describe('FilterDialog', () => {
  const setup = async () => {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    const trigger = (fixture.nativeElement as HTMLElement).querySelector(
      'button',
    ) as HTMLButtonElement;
    const dialog = () => document.querySelector('hlm-dialog-content') as HTMLElement | null;
    const button = (text: string) =>
      [...(dialog()?.querySelectorAll<HTMLButtonElement>('button') ?? [])].find(
        (b) => b.textContent?.trim() === text,
      );
    const label = (text: string) =>
      [...(dialog()?.querySelectorAll<HTMLLabelElement>('label') ?? [])].find((l) =>
        l.textContent?.trim().startsWith(text),
      );
    const open = async () => {
      trigger.click();
      await fixture.whenStable();
    };
    return { fixture, trigger, dialog, button, label, open };
  };

  it('shows a Filters button with the number of active filters', async () => {
    const { trigger } = await setup();
    expect(trigger.textContent).toContain('Filters');
    expect(trigger.getAttribute('aria-label')).toBe('Filters, 1 active');
  });

  it('opens a dialog with search and a labelled checkbox group per field', async () => {
    const { dialog, open } = await setup();
    await open();
    expect(dialog()?.querySelector('h3')?.textContent).toBe('Filters');
    expect(
      [...(dialog()?.querySelectorAll('legend') ?? [])].map((l) => l.textContent?.trim()),
    ).toEqual(['Connector', 'Author']);
    expect(dialog()?.querySelector('input[type="search"]')).not.toBeNull();
    const censys = dialog()?.querySelector('label[for$="-connector-censys"]');
    expect(censys?.textContent).toContain('4');
  });

  it('applies the draft (checkboxes + search) only on Apply', async () => {
    const { fixture, label, button, dialog, open } = await setup();
    await open();
    label('Shodan')?.click();
    const search = dialog()?.querySelector<HTMLInputElement>('input[type="search"]');
    if (search) {
      search.value = ' danfoss ';
      search.dispatchEvent(new Event('input'));
    }
    await fixture.whenStable();
    expect(fixture.componentInstance.results).toHaveLength(0);

    button('Apply')?.click();
    await fixture.whenStable();
    expect(fixture.componentInstance.results).toEqual([
      { values: { connector: ['censys', 'shodan'], author: [] }, search: 'danfoss' },
    ]);
  });

  it('Reset clears the draft; Apply then emits empty filters', async () => {
    const { fixture, button, open } = await setup();
    await open();
    expect(button('Reset')?.disabled).toBe(false);
    button('Reset')?.click();
    await fixture.whenStable();
    expect(button('Reset')?.disabled).toBe(true);
    button('Apply')?.click();
    await fixture.whenStable();
    expect(fixture.componentInstance.results).toEqual([
      { values: { connector: [], author: [] }, search: '' },
    ]);
  });
});

@Component({
  imports: [FilterDialog],
  template: `<ui-filter-dialog
    [fields]="fields"
    [values]="values"
    (applied)="results.push($event)"
  />`,
})
class SingleHost {
  readonly fields: FilterField[] = [
    {
      key: 'fp',
      label: 'False positives',
      single: { defaultValue: 'hide' },
      options: [
        { value: 'hide', label: 'Hide' },
        { value: 'include', label: 'Include' },
        { value: 'only', label: 'Only false positives', count: 3 },
      ],
    },
  ];
  values: Record<string, string[]> = {};
  readonly results: FilterDialogResult[] = [];
}

describe('FilterDialog single-choice field', () => {
  it('shows a toggle with the default selected; the default is not an active filter', async () => {
    const fixture = TestBed.createComponent(SingleHost);
    await fixture.whenStable();
    const trigger = (fixture.nativeElement as HTMLElement).querySelector(
      'button',
    ) as HTMLButtonElement;
    expect(trigger.getAttribute('aria-label')).toBe('Filters');
    trigger.click();
    await fixture.whenStable();
    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    const option = (text: string) =>
      [...dialog.querySelectorAll<HTMLButtonElement>('[hlmToggleGroupItem]')].find((b) =>
        b.textContent?.trim().startsWith(text),
      );
    expect(option('Hide')?.getAttribute('aria-pressed')).toBe('true');
    expect(option('Only false positives')?.textContent).toContain('3');

    option('Only false positives')?.click();
    await fixture.whenStable();
    [...dialog.querySelectorAll<HTMLButtonElement>('button')]
      .find((b) => b.textContent?.trim() === 'Apply')
      ?.click();
    await fixture.whenStable();
    expect(fixture.componentInstance.results).toEqual([{ values: { fp: ['only'] }, search: '' }]);
  });
});

@Component({
  imports: [FilterDialog],
  template: `<ui-filter-dialog [fields]="fields" [values]="values" (applied)="results.push($event)" />`,
})
class SearchableHost {
  readonly fields: FilterField[] = [
    {
      key: 'organization',
      label: 'Organization',
      searchable: true,
      options: Array.from({ length: 25 }, (_, i) => ({
        value: `Org ${i}`,
        label: `Org ${i}`,
        count: i,
      })),
    },
  ];
  values: Record<string, string[]> = { organization: ['Org 1'] };
  readonly results: FilterDialogResult[] = [];
}

describe('FilterDialog with a searchable field', () => {
  const labels = () =>
    [...document.querySelectorAll('hlm-dialog-content label')].map(
      (l) => l.querySelector('span')?.textContent?.trim(),
    );
  const note = () => document.querySelector('hlm-dialog-content fieldset p')?.textContent?.trim();
  const search = async (fixture: { whenStable(): Promise<unknown> }, text: string) => {
    const input = document.querySelector<HTMLInputElement>(
      'hlm-dialog-content input[aria-label="Search Organization"]',
    );
    if (!input) throw new Error('no search box');
    input.value = text;
    input.dispatchEvent(new Event('input'));
    await fixture.whenStable();
  };

  it('shows the checked options and the ten with the most items, then how many more there are', async () => {
    const fixture = TestBed.createComponent(SearchableHost);
    await fixture.whenStable();
    (fixture.nativeElement as HTMLElement).querySelector('button')?.click();
    await fixture.whenStable();
    expect(labels()).toEqual([
      'Org 1',
      'Org 24',
      'Org 23',
      'Org 22',
      'Org 21',
      'Org 20',
      'Org 19',
      'Org 18',
      'Org 17',
      'Org 16',
      'Org 15',
    ]);
    expect(note()).toBe('And 14 more: search to find them.');

    await search(fixture, 'org 2');
    expect(labels()).toEqual(['Org 1', 'Org 24', 'Org 23', 'Org 22', 'Org 21', 'Org 20', 'Org 2']);
    expect(note()).toBe('');

    await search(fixture, 'acme');
    expect(labels()).toEqual(['Org 1']);
    expect(note()).toBe('No organization matches “acme”.');
  });
});
