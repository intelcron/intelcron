import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { SearchBar, type SearchBarResult, type SearchScope } from './search-bar';

const SCOPES: SearchScope[] = [
  { value: 'ip', label: 'IP', placeholder: 'e.g. 198.51.100.7' },
  { value: 'domain', label: 'Domain', placeholder: 'e.g. example.org' },
];

@Component({
  imports: [SearchBar],
  template: `<ui-search-bar
    label="Search Observables"
    scopeLabel="Type"
    [scopes]="scopes"
    [scope]="scope()"
    [query]="query()"
    (searched)="results.push($event)"
  />`,
})
class Host {
  readonly scopes = SCOPES;
  readonly scope = signal<string | undefined>(undefined);
  readonly query = signal('');
  readonly results: SearchBarResult[] = [];
}

describe('SearchBar', () => {
  const setup = async () => {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    const input = () => el.querySelector('input[type="search"]') as HTMLInputElement;
    const type = (text: string) => {
      input().value = text;
      input().dispatchEvent(new Event('input'));
    };
    const trigger = () =>
      el.querySelector('#' + CSS.escape(input().id.replace('-query', '-scope'))) as HTMLElement;
    return { fixture, el, host: fixture.componentInstance, input, type, trigger };
  };

  it('starts on the first scope with its placeholder and labels every control', async () => {
    const { el, input, trigger } = await setup();
    expect(trigger().textContent).toContain('IP');
    expect(input().placeholder).toBe('e.g. 198.51.100.7');
    expect(el.querySelector('form[role="search"]')?.getAttribute('aria-label')).toBe(
      'Search Observables',
    );
    expect(el.querySelector(`label[for="${input().id}"]`)?.textContent).toContain('Search IP');
    expect(el.querySelector(`label[for="${trigger().id}"]`)?.textContent).toContain('Type');
  });

  it('does not emit while typing', async () => {
    const { host, type, fixture } = await setup();
    type('198.51');
    await fixture.whenStable();
    expect(host.results).toEqual([]);
  });

  it('emits the scope and trimmed text on the Search button', async () => {
    const { el, host, type } = await setup();
    type('  198.51 ');
    (el.querySelector('button[type="submit"]') as HTMLButtonElement).click();
    expect(host.results).toEqual([{ scope: 'ip', query: '198.51' }]);
  });

  it('emits on Enter in the input (form submit)', async () => {
    const { el, host, type } = await setup();
    type('198.51');
    el.querySelector('form')?.dispatchEvent(new Event('submit', { cancelable: true }));
    expect(host.results).toEqual([{ scope: 'ip', query: '198.51' }]);
  });

  it('emits an empty query to clear the search', async () => {
    const { el, host, fixture, type } = await setup();
    host.query.set('198.51');
    await fixture.whenStable();
    type('');
    (el.querySelector('button[type="submit"]') as HTMLButtonElement).click();
    expect(host.results).toEqual([{ scope: 'ip', query: '' }]);
  });

  it('shows the applied scope and query', async () => {
    const { host, fixture, input, trigger } = await setup();
    host.scope.set('domain');
    host.query.set('example');
    await fixture.whenStable();
    expect(input().value).toBe('example');
    expect(input().placeholder).toBe('e.g. example.org');
    expect(trigger().textContent).toContain('Domain');
  });

  it('chooses another scope from the select', async () => {
    Element.prototype.scrollIntoView ??= () => undefined; // jsdom has none; the select's key manager calls it
    const { el, host, fixture, trigger, type } = await setup();
    trigger().click();
    await fixture.whenStable();
    const option = [...document.querySelectorAll('[role="option"]')].find((o) =>
      o.textContent?.includes('Domain'),
    ) as HTMLElement;
    option.click();
    await fixture.whenStable();
    type('example');
    (el.querySelector('button[type="submit"]') as HTMLButtonElement).click();
    expect(host.results).toEqual([{ scope: 'domain', query: 'example' }]);
  });
});
