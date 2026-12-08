import { ChangeDetectionStrategy, Component, input } from '@angular/core';

export type StatTone = 'default' | 'success' | 'warning' | 'destructive';

/** A compact strip of key numbers: a labelled group of `ui-stat` items in a responsive grid. */
@Component({
  selector: 'ui-stats',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    role: 'group',
    '[attr.aria-label]': 'label()',
    class: 'grid gap-3 sm:grid-cols-2 xl:grid-cols-4',
  },
  template: '<ng-content />',
})
export class Stats {
  /** Accessible name of the group, e.g. "Key numbers". */
  readonly label = input.required<string>();
}

/**
 * One key number in a `ui-stats` strip: a small label (`dt`) and the value with an optional
 * one-line detail (projected content) on the same line (`dd`).
 */
@Component({
  selector: 'ui-stat',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'bg-card text-card-foreground block min-w-0 rounded-lg border px-4 py-3' },
  template: `
    <dl>
      <dt class="text-muted-foreground truncate text-xs">{{ label() }}</dt>
      <dd class="mt-0.5 flex min-w-0 items-baseline gap-2">
        <span
          class="shrink-0 text-xl font-semibold tabular-nums"
          [class.text-success]="tone() === 'success'"
          [class.text-warning]="tone() === 'warning'"
          [class.text-destructive]="tone() === 'destructive'"
          >{{ value() }}</span
        >
        <span class="text-muted-foreground min-w-0 truncate text-xs"><ng-content /></span>
      </dd>
    </dl>
  `,
})
export class Stat {
  readonly label = input.required<string>();
  /** Already formatted (e.g. with the number pipe, which may return null). */
  readonly value = input.required<string | number | null>();
  readonly tone = input<StatTone>('default');
}

export const StatImports = [Stats, Stat] as const;
