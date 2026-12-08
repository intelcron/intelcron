import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideCalendarPlus } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDatePickerImports } from '@spartan-ng/helm/date-picker';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { HlmTextareaImports } from '@spartan-ng/helm/textarea';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import { EVENT_CATEGORY_LABELS, type EventCategory, type MockEvent } from '../../mock/query-events';

export type NewEvent = Omit<MockEvent, 'id'>;

/** A new Event's time until one is picked: noon, so the marker sits mid-day on the chart. */
const DEFAULT_TIME = '12:00';

/** `HH:mm` in local time, as a time input takes it. */
const toTime = (d: Date) =>
  `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;

const formatDate = (d: Date) =>
  d.toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });

/**
 * "Add event" button + dialog: name, date and time (local, to the minute), category, optional link and note.
 * `open(event)` edits one.
 * Presentational: emits the new Event (`added`) or the changed one (`changed`); the container stores it.
 */
@Component({
  selector: 'app-add-event-dialog',
  imports: [
    NgIcon,
    HlmButtonImports,
    HlmDialogImports,
    HlmInputImports,
    HlmLabelImports,
    HlmTextareaImports,
    HlmDatePickerImports,
    HlmToggleGroupImports,
  ],
  providers: [provideIcons({ lucideCalendarPlus })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog #dialog="hlmDialog" (closed)="reset()">
      @if (showTrigger()) {
        <button hlmDialogTrigger hlmBtn variant="outline" size="sm" type="button">
          <ng-icon name="lucideCalendarPlus" aria-hidden="true" />Add event
        </button>
      }
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-lg">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>{{ editingId() ? 'Edit event' : 'Add event' }}</h3>
          <p hlmDialogDescription>
            Mark a real-world event on the chart, such as a CVE, an advisory or a known hack, to see
            how exposure changed afterwards.
          </p>
        </hlm-dialog-header>

        <form class="grid gap-4" (submit)="$event.preventDefault(); save(dialog)">
          <div class="grid gap-2">
            <label hlmLabel for="event-name">Name</label>
            <input
              hlmInput
              id="event-name"
              required
              autocomplete="off"
              placeholder="e.g. NCSC advisory: patch AK-SM"
              [value]="name()"
              (input)="name.set(valueOf($event))"
            />
          </div>

          <div class="grid gap-x-3 gap-y-2 sm:grid-cols-[1fr_9rem]">
            <div class="grid gap-2" role="group" aria-labelledby="event-date-label">
              <span hlmLabel id="event-date-label">Date</span>
              <hlm-date-picker
                [date]="date() ?? undefined"
                [maxDate]="maxDate()"
                [autoCloseOnSelect]="true"
                [formatDate]="formatDate"
                (dateChange)="date.set($event)"
              >
                <hlm-date-picker-trigger class="w-full">Pick a date</hlm-date-picker-trigger>
              </hlm-date-picker>
            </div>
            <div class="grid gap-2">
              <label hlmLabel for="event-time"
                >Time <span class="text-muted-foreground font-normal">(local)</span></label
              >
              <input
                hlmInput
                id="event-time"
                type="time"
                step="60"
                required
                [value]="time()"
                [attr.aria-invalid]="future() ? 'true' : null"
                [attr.aria-describedby]="future() ? 'event-time-error' : null"
                (input)="time.set(valueOf($event))"
              />
            </div>
            @if (future()) {
              <p id="event-time-error" class="text-destructive text-sm sm:col-span-2">
                An Event cannot be in the future.
              </p>
            }
          </div>

          <div class="grid gap-2">
            <span hlmLabel id="event-category-label">Category</span>
            <hlm-toggle-group
              type="single"
              variant="outline"
              size="sm"
              class="flex-wrap"
              aria-labelledby="event-category-label"
              [value]="category()"
              (valueChange)="setCategory($event)"
            >
              @for (c of categories; track c.id) {
                <button hlmToggleGroupItem [value]="c.id">{{ c.label }}</button>
              }
            </hlm-toggle-group>
          </div>

          <div class="grid gap-2">
            <label hlmLabel for="event-url"
              >Link <span class="text-muted-foreground font-normal">(optional)</span></label
            >
            <input
              hlmInput
              id="event-url"
              type="url"
              placeholder="https://"
              [value]="url()"
              [attr.aria-invalid]="urlInvalid() ? 'true' : null"
              [attr.aria-describedby]="urlInvalid() ? 'event-url-error' : null"
              (input)="url.set(valueOf($event))"
            />
            @if (urlInvalid()) {
              <p id="event-url-error" class="text-destructive text-sm">
                Enter a link that starts with http:// or https://.
              </p>
            }
          </div>

          <div class="grid gap-2">
            <label hlmLabel for="event-note"
              >Note <span class="text-muted-foreground font-normal">(optional)</span></label
            >
            <textarea
              hlmTextarea
              id="event-note"
              rows="2"
              [value]="note()"
              (input)="note.set(valueOf($event))"
            ></textarea>
          </div>

          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="!valid()">
              {{ editingId() ? 'Save changes' : 'Add event' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class AddEventDialog {
  /** Latest selectable date in the date picker (the picked date and time may also not be after now). */
  readonly maxDate = input<Date>(new Date());
  /** Show the "Add event" button (hidden for users who may not change Events). */
  readonly showTrigger = input(true);
  readonly added = output<NewEvent>();
  readonly changed = output<MockEvent>();
  private readonly dialog = viewChild.required(HlmDialog);
  protected readonly editingId = signal<string | null>(null);

  protected readonly categories = (Object.keys(EVENT_CATEGORY_LABELS) as EventCategory[]).map(
    (id) => ({
      id,
      label: EVENT_CATEGORY_LABELS[id],
    }),
  );
  protected readonly formatDate = formatDate;

  protected readonly name = signal('');
  protected readonly date = signal<Date | null>(null);
  /** Local time of day, `HH:mm` as the time input gives it. */
  protected readonly time = signal(DEFAULT_TIME);
  /** The picked date and time as one moment (local), or null while either is missing. */
  private readonly at = computed(() => {
    const date = this.date();
    const match = /^(\d{2}):(\d{2})/.exec(this.time());
    return date && match
      ? new Date(date.getFullYear(), date.getMonth(), date.getDate(), +match[1], +match[2])
      : null;
  });
  /** Whether the picked moment is after now (to the minute). */
  protected readonly future = computed(() => {
    const at = this.at();
    return !!at && at.getTime() > Date.now();
  });
  protected readonly category = signal<EventCategory>('advisory');
  protected readonly url = signal('');
  protected readonly note = signal('');
  protected readonly urlInvalid = computed(() => {
    const u = this.url().trim();
    return !!u && !/^https?:\/\/[^\s/]+/i.test(u);
  });
  protected readonly valid = computed(
    () =>
      this.name().trim().length > 0 && this.at() !== null && !this.future() && !this.urlInvalid(),
  );

  /** Opens the dialog filled with an Event to edit. */
  open(event: MockEvent): void {
    this.editingId.set(event.id);
    this.name.set(event.name);
    this.date.set(event.date);
    this.time.set(toTime(event.date));
    this.category.set(event.category);
    this.url.set(event.url ?? '');
    this.note.set(event.note ?? '');
    this.dialog().open();
  }

  protected valueOf(event: Event): string {
    const target = event.target;
    return target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement
      ? target.value
      : '';
  }

  protected setCategory(value: unknown): void {
    if (typeof value === 'string' && value in EVENT_CATEGORY_LABELS) {
      this.category.set(value as EventCategory);
    }
  }

  protected save(dialog: HlmDialog): void {
    const at = this.at();
    if (!this.valid() || !at) {
      return;
    }
    const event: NewEvent = {
      name: this.name().trim(),
      date: at,
      category: this.category(),
      url: this.url().trim() || undefined,
      note: this.note().trim() || undefined,
    };
    const id = this.editingId();
    if (id) {
      this.changed.emit({ ...event, id });
    } else {
      this.added.emit(event);
    }
    dialog.close();
  }

  protected reset(): void {
    this.editingId.set(null);
    this.name.set('');
    this.date.set(null);
    this.time.set(DEFAULT_TIME);
    this.category.set('advisory');
    this.url.set('');
    this.note.set('');
  }
}
