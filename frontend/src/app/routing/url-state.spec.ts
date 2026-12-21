import { Location } from '@angular/common';
import { provideLocationMocks } from '@angular/common/testing';
import { ChangeDetectionStrategy, Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import {
  choiceParam,
  encodedListParam,
  injectUrlState,
  listParam,
  pageParam,
  sortParam,
  textParam,
} from './url-state';

describe('URL state params', () => {
  it('reads text, defaulting to empty, and leaves blank text out', () => {
    const p = textParam();
    expect(p.parse(null)).toBe('');
    expect(p.parse('danfoss')).toBe('danfoss');
    expect(p.serialize('  ')).toBeNull();
    expect(p.serialize('nginx')).toBe('nginx');
  });

  it('reads lists of values that may contain commas, each percent-encoded', () => {
    const p = encodedListParam();
    expect(p.serialize(['Acme, Inc.', 'Beta'])).toBe('Acme%2C%20Inc.,Beta');
    expect(p.parse('Acme%2C%20Inc.,Beta,Beta,')).toEqual(['Acme, Inc.', 'Beta']);
    expect(p.parse('100%')).toEqual(['100%']);
    expect(p.serialize([])).toBeNull();
  });

  it('reads comma-separated lists, dropping unknown, empty and duplicate values', () => {
    const p = listParam(['shodan', 'censys']);
    expect(p.parse(null)).toEqual([]);
    expect(p.parse('shodan,,bogus,censys,shodan')).toEqual(['shodan', 'censys']);
    expect(listParam().parse('OT,NL')).toEqual(['OT', 'NL']);
    expect(p.serialize([])).toBeNull();
    expect(p.serialize(['shodan', 'censys'])).toBe('shodan,censys');
  });

  it('reads a choice, falling back to the default', () => {
    const p = choiceParam(['open', 'all'], 'open');
    expect(p.parse('all')).toBe('all');
    expect(p.parse('closed')).toBe('open');
    expect(p.parse(null)).toBe('open');
    expect(p.serialize('open')).toBeNull();
    expect(p.serialize('all')).toBe('all');
  });

  it('reads field.dir sorts on known fields only', () => {
    const p = sortParam(['name', 'lastRun'], { id: 'name', desc: false });
    expect(p.parse('lastRun.desc')).toEqual({ id: 'lastRun', desc: true });
    for (const bad of [null, '', 'bogus.asc', 'name', 'name.up', 'name.asc.x']) {
      expect(p.parse(bad)).toEqual({ id: 'name', desc: false });
    }
    expect(p.serialize({ id: 'name', desc: false })).toBeNull();
    expect(p.serialize({ id: 'name', desc: true })).toBe('name.desc');
  });

  it('reads whole page numbers from 1, else page 1', () => {
    const p = pageParam();
    expect(p.parse('3')).toBe(3);
    for (const bad of [null, '', '0', '-2', '1.5', 'x']) {
      expect(p.parse(bad)).toBe(1);
    }
    expect(p.serialize(1)).toBeNull();
    expect(p.serialize(4)).toBe('4');
  });
});

@Component({
  selector: 'app-url-state-host',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: '',
})
class Host {
  readonly state = injectUrlState({
    q: textParam(),
    connector: listParam(['shodan', 'censys']),
    status: choiceParam(['open', 'all'], 'open'),
    sort: sortParam(['name', 'lastRun'], { id: 'name', desc: false }),
    page: pageParam(),
  });
}

describe('injectUrlState', () => {
  let harness: RouterTestingHarness;
  let host: Host;
  const url = () => TestBed.inject(Router).url;
  const settle = () => new Promise((resolve) => setTimeout(resolve));

  beforeEach(async () => {
    TestBed.configureTestingModule({
      providers: [
        provideLocationMocks(),
        provideRouter([
          { path: 'list', component: Host },
          { path: 'other', component: Host },
        ]),
      ],
    });
    harness = await RouterTestingHarness.create();
  });

  async function open(path: string) {
    host = await harness.navigateByUrl(path, Host);
  }

  it('reads the state from the URL, with defaults for missing and invalid values', async () => {
    await open('/list?q=nginx&connector=shodan,bogus&status=all&sort=lastRun.desc&page=3');
    expect(host.state.q()).toBe('nginx');
    expect(host.state.connector()).toEqual(['shodan']);
    expect(host.state.status()).toBe('all');
    expect(host.state.sort()).toEqual({ id: 'lastRun', desc: true });
    expect(host.state.page()).toBe(3);

    await open('/list?status=closed&sort=evil&page=abc');
    expect(host.state.status()).toBe('open');
    expect(host.state.sort()).toEqual({ id: 'name', desc: false });
    expect(host.state.page()).toBe(1);
  });

  it('writes changes to the URL, leaving defaults out and resetting the page', async () => {
    await open('/list?page=3&keep=1');
    host.state.set({ connector: ['censys', 'shodan'], sort: { id: 'lastRun', desc: false } });
    await settle();
    expect(url()).toBe('/list?keep=1&connector=censys,shodan&sort=lastRun.asc');
    expect(host.state.connector()).toEqual(['censys', 'shodan']);

    host.state.set({ connector: [], sort: { id: 'name', desc: false }, status: 'open' });
    await settle();
    expect(url()).toBe('/list?keep=1');
  });

  it('does not notify a parameter when only another one changes', async () => {
    await open('/list?connector=shodan');
    const first = host.state.connector();
    host.state.set({ q: 'nginx' });
    await settle();
    expect(host.state.q()).toBe('nginx');
    expect(host.state.connector()).toBe(first);
  });

  it('replaces the history entry for filters, and adds one for a page change', async () => {
    const location = TestBed.inject(Location);
    await open('/other');
    await open('/list');

    host.state.set({ q: 'n' });
    await settle();
    host.state.set({ q: 'nginx' });
    await settle();
    host.state.set({ page: 2 });
    await settle();
    expect(url()).toBe('/list?q=nginx&page=2');

    location.back();
    await settle();
    expect(location.path()).toBe('/list?q=nginx');
    location.back();
    await settle();
    expect(location.path()).toBe('/other');
  });

  it('replaces the history entry for a page change when asked', async () => {
    const location = TestBed.inject(Location);
    await open('/other');
    await open('/list?page=9');
    host.state.set({ page: 2 }, { replaceUrl: true });
    await settle();
    expect(url()).toBe('/list?page=2');
    location.back();
    await settle();
    expect(location.path()).toBe('/other');
  });
});
