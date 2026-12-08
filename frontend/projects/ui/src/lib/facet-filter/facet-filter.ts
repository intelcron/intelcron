import { LowerCasePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, model } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideChevronDown, lucideX } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDropdownMenuImports } from '@spartan-ng/helm/dropdown-menu';

export interface FacetOption {
  value: string;
  label: string;
  /** Optional number of matching items, shown next to the option. */
  count?: number;
}

/**
 * Multi-select filter for table toolbars: a button that opens a menu of checkbox options
 * (Spartan dropdown-menu on Angular CDK menu: keyboard + ARIA). Shows how many options are
 * selected and offers "Clear". Two-way `selected`.
 */
@Component({
  selector: 'ui-facet-filter',
  imports: [LowerCasePipe, NgIcon, HlmButtonImports, HlmDropdownMenuImports],
  providers: [provideIcons({ lucideChevronDown, lucideX })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'inline-flex' },
  template: `
    <button
      hlmBtn
      variant="outline"
      size="sm"
      type="button"
      class="gap-1.5"
      [class.border-primary]="selected().length > 0"
      [disabled]="disabled()"
      [hlmDropdownMenuTrigger]="menu"
      align="start"
      [attr.aria-label]="buttonLabel()"
    >
      {{ label() }}
      @if (selected().length) {
        <span
          class="bg-primary text-primary-foreground rounded-full px-1.5 text-xs leading-5 tabular-nums"
        >
          {{ selected().length }}
        </span>
      }
      <ng-icon name="lucideChevronDown" class="text-muted-foreground" aria-hidden="true" />
    </button>

    <ng-template #menu>
      <hlm-dropdown-menu class="max-h-80 min-w-48 overflow-y-auto">
        @for (option of options(); track option.value) {
          <button
            hlmDropdownMenuCheckbox
            type="button"
            [checked]="isSelected(option.value)"
            (triggered)="toggle(option.value)"
          >
            <span class="min-w-0 flex-1 truncate">{{ option.label }}</span>
            @if (option.count !== undefined) {
              <span class="text-muted-foreground me-5 text-xs tabular-nums">{{
                option.count
              }}</span>
            }
            <hlm-dropdown-menu-checkbox-indicator />
          </button>
        } @empty {
          <p class="text-muted-foreground px-2 py-1.5 text-sm">No options</p>
        }
        @if (selected().length) {
          <hlm-dropdown-menu-separator />
          <button hlmDropdownMenuItem type="button" (triggered)="clear()">
            <ng-icon name="lucideX" aria-hidden="true" />Clear {{ label() | lowercase }} filter
          </button>
        }
      </hlm-dropdown-menu>
    </ng-template>
  `,
})
export class FacetFilter {
  /** Visible button text, e.g. "Connector". */
  readonly label = input.required<string>();
  readonly options = input<readonly FacetOption[]>([]);
  readonly disabled = input(false);
  /** Selected option values (two-way). */
  readonly selected = model<readonly string[]>([]);

  protected readonly buttonLabel = computed(() => {
    const n = this.selected().length;
    return n ? `${this.label()} filter, ${n} selected` : `${this.label()} filter`;
  });

  protected isSelected(value: string): boolean {
    return this.selected().includes(value);
  }

  protected toggle(value: string): void {
    this.selected.update((current) =>
      current.includes(value) ? current.filter((v) => v !== value) : [...current, value],
    );
  }

  protected clear(): void {
    this.selected.set([]);
  }
}
