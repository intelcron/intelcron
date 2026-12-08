import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { AddEventDialog, type NewEvent } from './add-event-dialog';

@Component({
  imports: [AddEventDialog],
  template: `<app-add-event-dialog [maxDate]="maxDate" (added)="added.push($event)" />`,
})
class Host {
  readonly maxDate = new Date(2026, 10, 28, 15, 0);
  readonly added: NewEvent[] = [];
}

describe('AddEventDialog', () => {
  // A fixed "now" (only Date is faked): 28 Nov 2026, 15:00 local.
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date(2026, 10, 28, 15, 0));
  });
  afterEach(() => vi.useRealTimers());

  const pickDay = async (
    fixture: { whenStable(): Promise<unknown> },
    dialog: HTMLElement,
    day: string,
  ) => {
    dialog.querySelector<HTMLButtonElement>('hlm-date-picker-trigger button')?.click();
    await fixture.whenStable();
    [...document.querySelectorAll<HTMLButtonElement>('button[brnCalendarCellButton]')]
      .find((b) => b.textContent?.trim() === day && !b.hasAttribute('data-outside'))
      ?.click();
    await fixture.whenStable();
  };
  const setTime = (dialog: HTMLElement, value: string) => {
    const time = dialog.querySelector<HTMLInputElement>('#event-time');
    if (time) {
      time.value = value;
      time.dispatchEvent(new Event('input'));
    }
  };

  it('collects name, date, time and category and emits the new Event', async () => {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    (fixture.nativeElement as HTMLElement)
      .querySelector<HTMLButtonElement>('button[hlmDialogTrigger]')
      ?.click();
    await fixture.whenStable();

    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    expect(dialog.querySelector('h3')?.textContent).toBe('Add event');
    const submit = () =>
      [...dialog.querySelectorAll<HTMLButtonElement>('button[type="submit"]')].find((b) =>
        b.textContent?.includes('Add event'),
      );
    expect(submit()?.disabled).toBe(true);

    const name = dialog.querySelector<HTMLInputElement>('#event-name');
    expect(document.querySelector('label[for="event-name"]')?.textContent).toContain('Name');
    if (name) {
      name.value = 'NCSC advisory';
      name.dispatchEvent(new Event('input'));
    }
    await pickDay(fixture, dialog, '1');
    const time = dialog.querySelector<HTMLInputElement>('#event-time');
    expect(time?.type).toBe('time');
    expect(time?.value).toBe('12:00');
    expect(document.querySelector('label[for="event-time"]')?.textContent).toContain('Time');
    setTime(dialog, '08:05');
    [...dialog.querySelectorAll<HTMLButtonElement>('button[hlmToggleGroupItem]')]
      .find((b) => b.textContent?.trim() === 'Incident')
      ?.click();
    await fixture.whenStable();

    expect(submit()?.disabled).toBe(false);
    submit()?.click();
    await fixture.whenStable();

    const [event] = fixture.componentInstance.added;
    expect(event).toMatchObject({ name: 'NCSC advisory', category: 'incident' });
    expect(event.date).toEqual(new Date(2026, 10, 1, 8, 5));
  });

  it('refuses a time later today, with an error tied to the time input', async () => {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    (fixture.nativeElement as HTMLElement)
      .querySelector<HTMLButtonElement>('button[hlmDialogTrigger]')
      ?.click();
    await fixture.whenStable();
    const dialog = document.querySelector('hlm-dialog-content') as HTMLElement;
    const name = dialog.querySelector<HTMLInputElement>('#event-name');
    if (name) {
      name.value = 'Hack';
      name.dispatchEvent(new Event('input'));
    }
    await pickDay(fixture, dialog, '28');
    const submit = () =>
      [...dialog.querySelectorAll<HTMLButtonElement>('button[type="submit"]')].find((b) =>
        b.textContent?.includes('Add event'),
      );

    setTime(dialog, '15:01');
    await fixture.whenStable();
    const time = dialog.querySelector<HTMLInputElement>('#event-time');
    expect(time?.getAttribute('aria-invalid')).toBe('true');
    expect(time?.getAttribute('aria-describedby')).toBe('event-time-error');
    expect(dialog.querySelector('#event-time-error')?.textContent).toContain(
      'An Event cannot be in the future.',
    );
    expect(submit()?.disabled).toBe(true);

    setTime(dialog, '15:00');
    await fixture.whenStable();
    expect(dialog.querySelector('#event-time-error')).toBeNull();
    expect(submit()?.disabled).toBe(false);
  });
});
