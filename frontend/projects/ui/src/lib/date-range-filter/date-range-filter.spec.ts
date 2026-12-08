import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import {
  allRange,
  DEFAULT_DATE_RANGE_PRESETS,
  type DateRange,
  DateRangeFilter,
  presetRange,
} from './date-range-filter';

const NOW = new Date('2026-11-20T12:00:00Z');
const DAY = 86_400_000;

@Component({
  imports: [DateRangeFilter],
  template: `<ui-date-range-filter [(value)]="range" [now]="now" [showAll]="showAll()" />`,
})
class Host {
  readonly now = NOW;
  readonly showAll = signal(false);
  readonly range = signal<DateRange>(presetRange(DEFAULT_DATE_RANGE_PRESETS[1], NOW));
}

describe('DateRangeFilter', () => {
  const setup = async () => {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    const presetButton = (label: string) =>
      el.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
    return { fixture, el, presetButton };
  };

  it('computes preset ranges back from "now"', () => {
    const range = presetRange(DEFAULT_DATE_RANGE_PRESETS[0], NOW);
    expect(range.preset).toBe('3d');
    expect(NOW.getTime() - range.from.getTime()).toBe(3 * DAY);
    expect(range.to).toBe(NOW);
  });

  it('shows labelled presets with the current one pressed', async () => {
    const { presetButton } = await setup();
    expect(presetButton('Last 3 days')?.getAttribute('aria-pressed')).toBe('false');
    expect(presetButton('Last 7 days')?.getAttribute('aria-pressed')).toBe('true');
    expect(presetButton('Last 30 days')).not.toBeNull();
  });

  it('updates the two-way value when a preset is clicked', async () => {
    const { fixture, presetButton } = await setup();
    presetButton('Last 30 days')?.click();
    await fixture.whenStable();
    const value = fixture.componentInstance.range();
    expect(value.preset).toBe('30d');
    expect(NOW.getTime() - value.from.getTime()).toBe(30 * DAY);
    expect(presetButton('Last 30 days')?.getAttribute('aria-pressed')).toBe('true');
  });

  it('offers "All" only when asked, and selects everything up to now with it', async () => {
    const { fixture, presetButton } = await setup();
    expect(presetButton('All time')).toBeNull();
    fixture.componentInstance.showAll.set(true);
    await fixture.whenStable();
    presetButton('All time')?.click();
    await fixture.whenStable();
    expect(fixture.componentInstance.range()).toEqual(allRange(NOW));
    expect(allRange(NOW).from.getTime()).toBe(0);
    expect(presetButton('All time')?.getAttribute('aria-pressed')).toBe('true');
    expect(presetButton('Last 7 days')?.getAttribute('aria-pressed')).toBe('false');

    presetButton('Last 7 days')?.click();
    await fixture.whenStable();
    expect(fixture.componentInstance.range().preset).toBe('7d');
  });

  it('selects a custom range from the calendar and clears the preset', async () => {
    const { fixture, el, presetButton } = await setup();
    el.querySelector<HTMLButtonElement>('hlm-date-picker-trigger button')?.click();
    await fixture.whenStable();

    const day = (n: number) =>
      [...document.querySelectorAll<HTMLButtonElement>('button[brnCalendarCellButton]')].find(
        (b) => b.textContent?.trim() === String(n) && !b.hasAttribute('data-outside'),
      );
    day(10)?.click();
    await fixture.whenStable();
    day(15)?.click();
    await fixture.whenStable();

    const value = fixture.componentInstance.range();
    expect(value.preset).toBe('custom');
    expect(value.from.getDate()).toBe(10);
    expect(value.to.getDate()).toBe(15);
    expect(value.to.getHours()).toBe(23);
    expect(presetButton('Last 7 days')?.getAttribute('aria-pressed')).toBe('false');
    expect(el.querySelector('hlm-date-picker-trigger')?.textContent).toContain('15');
  });
});
