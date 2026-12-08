import { ChangeDetectionStrategy, Component, computed, input, model } from '@angular/core';
import { HlmDatePickerImports } from '@spartan-ng/helm/date-picker';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';

export interface DateRangePreset {
  id: string;
  /** Visible label, e.g. "7 days" (shown after a "Last" group label). */
  label: string;
  days: number;
}

export interface DateRange {
  /** Preset id, or 'custom' for a range picked in the calendar. */
  preset: string;
  from: Date;
  to: Date;
}

export const DEFAULT_DATE_RANGE_PRESETS: readonly DateRangePreset[] = [
  { id: '3d', label: '3 days', days: 3 },
  { id: '7d', label: '7 days', days: 7 },
  { id: '14d', label: '14 days', days: 14 },
  { id: '30d', label: '30 days', days: 30 },
];

const DAY = 86_400_000;

/** Range for a preset: the last N days up to `now`. */
export function presetRange(preset: DateRangePreset, now: Date): DateRange {
  return { preset: preset.id, from: new Date(now.getTime() - preset.days * DAY), to: now };
}

const formatDate = (d: Date) => d.toLocaleDateString(undefined, { day: 'numeric', month: 'short' });

/**
 * Date range filter: quick presets ("Last 3 / 7 / 14 / 30 days") plus a custom range from a
 * calendar popover. Composes Spartan toggle-group and date-range-picker; two-way `value`.
 */
@Component({
  selector: 'ui-date-range-filter',
  imports: [HlmToggleGroupImports, HlmDatePickerImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'flex flex-wrap items-center gap-2' },
  template: `
    <span class="text-muted-foreground text-sm" [id]="labelId">Last</span>
    <hlm-toggle-group
      type="single"
      variant="outline"
      size="sm"
      [attr.aria-labelledby]="labelId"
      [value]="selectedPreset()"
      (valueChange)="selectPreset($event)"
    >
      @for (preset of presets(); track preset.id) {
        <button hlmToggleGroupItem [value]="preset.id" [aria-label]="'Last ' + preset.label">
          {{ preset.label }}
        </button>
      }
    </hlm-toggle-group>
    <hlm-date-range-picker
      [date]="customDates()"
      [maxDate]="now()"
      [autoCloseOnEndSelection]="true"
      [formatDates]="formatDates"
      align="end"
      (dateChange)="selectCustom($event)"
    >
      <hlm-date-picker-trigger
        [variant]="value().preset === 'custom' ? 'secondary' : 'outline'"
        class="h-8 text-sm"
      >
        Custom range
      </hlm-date-picker-trigger>
    </hlm-date-range-picker>
  `,
})
export class DateRangeFilter {
  private static nextId = 0;

  readonly presets = input<readonly DateRangePreset[]>(DEFAULT_DATE_RANGE_PRESETS);
  /** Reference "now" for presets (injectable for mocks and tests). */
  readonly now = input<Date>(new Date());
  readonly value = model.required<DateRange>();

  protected readonly labelId = `ui-date-range-label-${DateRangeFilter.nextId++}`;

  protected readonly selectedPreset = computed(() => {
    const preset = this.value().preset;
    return preset === 'custom' ? null : preset;
  });

  protected readonly customDates = computed<[Date, Date] | undefined>(() => {
    const v = this.value();
    return v.preset === 'custom' ? [v.from, v.to] : undefined;
  });

  protected readonly formatDates = (dates: [Date | null, Date | null]) =>
    dates
      .filter((d): d is Date => d instanceof Date)
      .map(formatDate)
      .join(' – ');

  protected selectPreset(id: unknown): void {
    const preset = this.presets().find((p) => p.id === id);
    if (preset) {
      this.value.set(presetRange(preset, this.now()));
    }
  }

  protected selectCustom(dates: [Date, Date] | null): void {
    if (!dates) {
      return;
    }
    const [start, end] = dates;
    const from = new Date(start.getFullYear(), start.getMonth(), start.getDate());
    const to = new Date(end.getFullYear(), end.getMonth(), end.getDate(), 23, 59, 59, 999);
    this.value.set({ preset: 'custom', from, to });
  }
}
