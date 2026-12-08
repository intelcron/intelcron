import { ChangeDetectionStrategy, Component, computed, input, model, signal } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideSearch } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCheckboxImports } from '@spartan-ng/helm/checkbox';
import { HlmInputGroupImports } from '@spartan-ng/helm/input-group';
import { CONNECTOR_LABELS, type ConnectorId } from '../../mock/query-tree';

/** A Query as the picker shows it. */
export interface PickerQuery {
  id: string;
  name: string;
  connector: ConnectorId;
  status: 'active' | 'paused';
  /** The query string, shown under the name. */
  query: string;
}

/**
 * Pick Queries for a Unified view: search (name, query string, Connector), a Connector filter for the Connectors
 * in the list, and a checkbox per Query (with a Paused badge). `selected` is two-way; at most `max` can be picked.
 * Presentational: used by Create Unified view and by Add Queries on a view.
 */
@Component({
  selector: 'app-query-picker',
  imports: [NgIcon, HlmBadgeImports, HlmButtonImports, HlmCheckboxImports, HlmInputGroupImports],
  providers: [provideIcons({ lucideSearch })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block' },
  template: `
    <div class="grid gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <hlm-input-group class="h-8 min-w-48 flex-1">
          <hlm-input-group-addon
            ><ng-icon name="lucideSearch" aria-hidden="true"
          /></hlm-input-group-addon>
          <input
            hlmInputGroupInput
            type="search"
            placeholder="Search Queries…"
            [attr.aria-label]="'Search ' + label()"
            [value]="search()"
            (input)="search.set($any($event.target).value)"
          />
        </hlm-input-group>
        @if (connectors().length > 1) {
          <div class="flex flex-wrap gap-1" role="group" aria-label="Filter by Connector">
            @for (c of connectors(); track c) {
              <button
                hlmBtn
                size="sm"
                type="button"
                class="h-8"
                [variant]="connector() === c ? 'secondary' : 'ghost'"
                [attr.aria-pressed]="connector() === c"
                (click)="connector.set(connector() === c ? '' : c)"
              >
                {{ connectorLabels[c] }}
              </button>
            }
          </div>
        }
      </div>

      <ul class="max-h-80 divide-y overflow-y-auto rounded-md border" [attr.aria-label]="label()">
        @for (q of filtered(); track q.id) {
          <li class="flex items-start gap-3 px-3 py-2.5">
            <hlm-checkbox
              class="mt-0.5"
              [inputId]="idPrefix() + q.id"
              [checked]="selected().includes(q.id)"
              [disabled]="full() && !selected().includes(q.id)"
              (checkedChange)="toggle(q.id, $event)"
            />
            <label [for]="idPrefix() + q.id" class="min-w-0 flex-1 cursor-pointer space-y-1">
              <span class="flex flex-wrap items-center gap-2">
                <span hlmBadge variant="outline">{{ connectorLabels[q.connector] }}</span>
                <span class="text-sm font-medium">{{ q.name }}</span>
                @if (q.status === 'paused') {
                  <span hlmBadge variant="outline" class="text-warning border-warning/40"
                    >Paused</span
                  >
                }
              </span>
              <span class="text-muted-foreground block truncate font-mono text-xs">{{
                q.query
              }}</span>
            </label>
          </li>
        } @empty {
          <li class="text-muted-foreground px-3 py-6 text-center text-sm">
            {{ queries().length ? 'No Queries match.' : 'There are no Queries to pick yet.' }}
          </li>
        }
      </ul>
      <p class="text-muted-foreground text-xs" aria-live="polite">
        {{ selected().length }} selected
        @if (full()) {
          · the most a view can have
        }
      </p>
    </div>
  `,
})
export class QueryPicker {
  readonly queries = input.required<readonly PickerQuery[]>();
  readonly selected = model<string[]>([]);
  /** Accessible name of the list (and the search box). */
  readonly label = input('Queries');
  /** The most that can be picked (more checkboxes are disabled). */
  readonly max = input(Number.POSITIVE_INFINITY);
  /** Prefix for the checkbox ids, unique per page. */
  readonly idPrefix = input('pick-');

  protected readonly search = signal('');
  protected readonly connector = signal<ConnectorId | ''>('');
  protected readonly connectorLabels = CONNECTOR_LABELS;

  protected readonly connectors = computed(() =>
    (Object.keys(CONNECTOR_LABELS) as ConnectorId[]).filter((c) =>
      this.queries().some((q) => q.connector === c),
    ),
  );
  protected readonly full = computed(() => this.selected().length >= this.max());

  protected readonly filtered = computed(() => {
    const s = this.search().trim().toLowerCase();
    const c = this.connector();
    return this.queries().filter(
      (q) =>
        (!c || q.connector === c) &&
        (!s ||
          q.name.toLowerCase().includes(s) ||
          q.query.toLowerCase().includes(s) ||
          CONNECTOR_LABELS[q.connector].toLowerCase().includes(s)),
    );
  });

  protected toggle(id: string, checked: boolean): void {
    this.selected.update((ids) =>
      checked ? [...ids.filter((x) => x !== id), id] : ids.filter((x) => x !== id),
    );
  }

  /** Clears the search and Connector filter (e.g. when a dialog closes). */
  reset(): void {
    this.search.set('');
    this.connector.set('');
  }
}
