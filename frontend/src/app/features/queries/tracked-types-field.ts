import { ChangeDetectionStrategy, Component, computed, input, model } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideBellRing, lucideChartColumn, lucideDatabase, lucideHistory } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCheckboxImports } from '@spartan-ng/helm/checkbox';
import { OBSERVABLE_TYPE_LABELS, type ObservableType } from '../../mock/query-detail';
import { CONNECTOR_LABELS, type ConnectorId } from '../../mock/query-tree';
import {
  ALL_OBSERVABLE_TYPES,
  DEFAULT_TRACKED_TYPES,
  OBSERVABLE_TYPE_HINTS,
  typeList,
} from '../../mock/tracked-types';

let nextId = 0;

/**
 * "Tracked Observable types": a checkbox per Observable type (with hint and Connector default marker) plus a live
 * "What this affects" panel (chart, alerts, what is always kept, changing later, quota).
 * Presentational: two-way `value`. Used on Create Query and in the Change dialog.
 */
@Component({
  selector: 'app-tracked-types-field',
  imports: [NgIcon, HlmButtonImports, HlmCheckboxImports],
  providers: [provideIcons({ lucideBellRing, lucideChartColumn, lucideDatabase, lucideHistory })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <fieldset class="grid gap-3" [attr.aria-describedby]="uid + '-impact'">
      <legend class="mb-1 text-sm font-medium">Tracked Observable types</legend>
      <p class="text-muted-foreground -mt-1 text-xs">
        Which Observable types count as <em>new</em> for this Query.
      </p>
      <div class="grid gap-x-4 gap-y-2.5 sm:grid-cols-2">
        @for (type of allTypes; track type) {
          <div class="flex items-start gap-2">
            <hlm-checkbox
              class="mt-0.5"
              [inputId]="uid + '-' + type"
              [checked]="value().includes(type)"
              [disabled]="value().length === 1 && value().includes(type)"
              (checkedChange)="toggle(type, $event)"
            />
            <label [for]="uid + '-' + type" class="cursor-pointer space-y-0.5">
              <span class="flex items-center gap-1.5 text-sm font-medium">
                {{ labels[type] }}
                @if (defaults().includes(type)) {
                  <span class="text-muted-foreground text-[11px] font-normal">· default</span>
                }
              </span>
              <span class="text-muted-foreground block text-xs">{{ hints[type] }}</span>
            </label>
          </div>
        }
      </div>
      <div class="flex flex-wrap items-center gap-x-3 text-xs">
        <span class="text-muted-foreground">At least one type.</span>
        @if (!isDefault()) {
          <button
            hlmBtn
            variant="link"
            size="sm"
            type="button"
            class="h-auto px-0 text-xs"
            (click)="value.set(defaults())"
          >
            Reset to {{ connectorLabel() }} defaults
          </button>
        }
      </div>
    </fieldset>

    <div
      [id]="uid + '-impact'"
      class="bg-muted/60 mt-4 space-y-2.5 rounded-md border p-4 text-sm"
      aria-live="polite"
    >
      <p class="font-medium">What this affects</p>
      <ul class="space-y-2">
        <li class="flex gap-2">
          <ng-icon
            name="lucideChartColumn"
            class="text-muted-foreground mt-0.5 shrink-0"
            aria-hidden="true"
          />
          <span
            ><strong>Chart and key numbers:</strong> "New Observables" counts only
            {{ tracked() }}.</span
          >
        </li>
        <li class="flex gap-2">
          <ng-icon
            name="lucideBellRing"
            class="text-muted-foreground mt-0.5 shrink-0"
            aria-hidden="true"
          />
          <span>
            <strong>Alerts: </strong><em>New hit</em> fires only for a new {{ trackedOr() }}. A rule
            can narrow this, not widen it.
          </span>
        </li>
        <li class="flex gap-2">
          <ng-icon
            name="lucideDatabase"
            class="text-muted-foreground mt-0.5 shrink-0"
            aria-hidden="true"
          />
          <span
            ><strong>Always kept:</strong> every Run still extracts all types; they stay visible in
            the Observables lists.</span
          >
        </li>
        <li class="flex gap-2">
          <ng-icon
            name="lucideHistory"
            class="text-muted-foreground mt-0.5 shrink-0"
            aria-hidden="true"
          />
          <span>
            <strong>Change later:</strong> recalculated over the whole history, nothing is lost.
            Alerts already sent stay as they were. No effect on quota.
          </span>
        </li>
      </ul>
    </div>
  `,
})
export class TrackedTypesField {
  readonly value = model.required<readonly ObservableType[]>();
  readonly connector = input.required<ConnectorId>();

  protected readonly uid = `tracked-${nextId++}`;
  protected readonly allTypes = ALL_OBSERVABLE_TYPES;
  protected readonly labels = OBSERVABLE_TYPE_LABELS;
  protected readonly hints = OBSERVABLE_TYPE_HINTS;

  protected readonly defaults = computed(() => [...DEFAULT_TRACKED_TYPES[this.connector()]]);
  protected readonly connectorLabel = computed(() => CONNECTOR_LABELS[this.connector()]);
  protected readonly isDefault = computed(() => {
    const d = this.defaults();
    return d.length === this.value().length && d.every((t) => this.value().includes(t));
  });
  protected readonly tracked = computed(() => typeList(this.value(), OBSERVABLE_TYPE_LABELS));
  protected readonly trackedOr = computed(() => {
    const names = this.value().map((t) => OBSERVABLE_TYPE_LABELS[t]);
    return names.length > 1
      ? `${names.slice(0, -1).join(', ')} or ${names[names.length - 1]}`
      : (names[0] ?? '');
  });

  protected toggle(type: ObservableType, checked: boolean): void {
    this.value.update((types) => {
      const next = checked ? [...types, type] : types.filter((t) => t !== type);
      return next.length ? ALL_OBSERVABLE_TYPES.filter((t) => next.includes(t)) : types;
    });
  }
}
