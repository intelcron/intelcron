import { DatePipe, DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideExternalLink,
  lucideMinus,
  lucidePencil,
  lucideTrash2,
  lucideTrendingDown,
  lucideTrendingUp,
} from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { EVENT_CATEGORY_LABELS, type MockEvent } from '../../mock/query-events';
import type { ExposureChange } from './exposure-change';

export interface EventRow {
  event: MockEvent;
  /** Number shown on the chart marker and in the list. */
  number: number;
  /** Avg Results before vs after the event; null when there is not enough data yet. */
  change: ExposureChange | null;
  /** Whether the event falls inside the chart's selected date range. */
  inRange: boolean;
}

/** Events marked on the trend chart, each with the exposure change it coincides with. Presentational. */
@Component({
  selector: 'app-events-list',
  imports: [DatePipe, DecimalPipe, NgIcon, HlmBadgeImports, HlmButtonImports],
  providers: [
    provideIcons({
      lucideExternalLink,
      lucideMinus,
      lucidePencil,
      lucideTrash2,
      lucideTrendingDown,
      lucideTrendingUp,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (rows().length) {
      <ul class="divide-y rounded-md border">
        @for (row of rows(); track row.event.id) {
          <li class="flex flex-col gap-2 px-3 py-2.5 sm:flex-row sm:items-center sm:gap-4">
            <div class="min-w-0 flex-1 space-y-1">
              <div class="flex flex-wrap items-center gap-2">
                <span
                  class="bg-foreground text-background inline-flex h-5 min-w-5 items-center justify-center rounded-full px-1.5 text-[10px] font-semibold tabular-nums"
                  aria-hidden="true"
                  >{{ row.number }}</span
                >
                <span class="sr-only">Marker {{ row.number }}:</span>
                <span hlmBadge variant="outline">{{ categoryLabels[row.event.category] }}</span>
                <span class="min-w-0 truncate text-sm font-medium">{{ row.event.name }}</span>
                @if (row.event.url) {
                  <a
                    [href]="row.event.url"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="text-muted-foreground hover:text-foreground inline-flex"
                    [attr.aria-label]="'Open link for ' + row.event.name + ' (new tab)'"
                  >
                    <ng-icon name="lucideExternalLink" size="14" aria-hidden="true" />
                  </a>
                }
              </div>
              <p class="text-muted-foreground text-xs">
                <time [attr.datetime]="row.event.date.toISOString()">{{
                  row.event.date | date: 'MMM d, y, HH:mm'
                }}</time>
                @if (!row.inRange) {
                  · outside the selected range
                }
                @if (row.event.note) {
                  · {{ row.event.note }}
                }
              </p>
            </div>

            <div class="flex shrink-0 items-center gap-3">
              @if (row.change; as c) {
                <p
                  class="text-sm tabular-nums"
                  [title]="
                    'Avg Results per Run: ' +
                    (c.before | number: '1.0-0') +
                    ' before, ' +
                    (c.after | number: '1.0-0') +
                    ' after'
                  "
                >
                  <ng-icon
                    [name]="
                      c.pct < 0
                        ? 'lucideTrendingDown'
                        : c.pct > 0
                          ? 'lucideTrendingUp'
                          : 'lucideMinus'
                    "
                    class="me-1 align-[-2px]"
                    aria-hidden="true"
                  />
                  <strong>{{ c.pct > 0 ? '+' : c.pct < 0 ? '−' : '' }}{{ abs(c.pct) }}%</strong>
                  <span class="text-muted-foreground"> Results after (7 days)</span>
                </p>
              } @else {
                <p class="text-muted-foreground text-sm">Too early to compare</p>
              }
              @if (editable()) {
                @if (editable() === 'full') {
                  <button
                    hlmBtn
                    variant="ghost"
                    size="icon-sm"
                    type="button"
                    [attr.aria-label]="'Edit event ' + row.event.name"
                    (click)="edit.emit(row.event.id)"
                  >
                    <ng-icon name="lucidePencil" aria-hidden="true" />
                  </button>
                }
                <button
                  hlmBtn
                  variant="ghost"
                  size="icon-sm"
                  type="button"
                  [attr.aria-label]="'Remove event ' + row.event.name"
                  (click)="remove.emit(row.event.id)"
                >
                  <ng-icon name="lucideTrash2" aria-hidden="true" />
                </button>
              }
            </div>
          </li>
        }
      </ul>
    } @else {
      <p
        class="text-muted-foreground rounded-md border border-dashed px-3 py-4 text-center text-sm"
      >
        No events yet. Add one to see how exposure changed after, for example, an advisory.
      </p>
    }
  `,
})
export class EventsList {
  readonly rows = input.required<readonly EventRow[]>();
  /** 'full': Edit and Remove; 'remove': Remove only (prototype); false: read-only. */
  readonly editable = input<'full' | 'remove' | false>('remove');
  readonly remove = output<string>();
  readonly edit = output<string>();

  protected readonly categoryLabels = EVENT_CATEGORY_LABELS;
  protected readonly abs = Math.abs;
}
