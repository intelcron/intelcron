import { ChangeDetectionStrategy, Component, computed, input, output, signal } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideListFilter, lucideSearch } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCheckboxImports } from '@spartan-ng/helm/checkbox';
import { HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmInputGroupImports } from '@spartan-ng/helm/input-group';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import type { FacetOption } from '../facet-filter/facet-filter';

/** One filterable field, e.g. Connector with its options. */
export interface FilterField {
  key: string;
  label: string;
  options: readonly FacetOption[];
  /**
   * Single choice (shown as a segmented toggle) instead of checkboxes. The field's value is `[]` while
   * `defaultValue` is chosen, so the default does not count as an active filter.
   */
  single?: { defaultValue: string };
  /**
   * For long option lists (e.g. hundreds of organizations): a search box over the field's options, which shows
   * only the checked options and the first `SEARCHABLE_FIELD_LIMIT` others (most items first, or those matching
   * the search), with how many more there are.
   */
  searchable?: boolean;
}

/** Unchecked options a searchable field shows at once. */
export const SEARCHABLE_FIELD_LIMIT = 10;

/** The options a field shows, and how many it leaves out. */
interface VisibleOptions {
  options: readonly FacetOption[];
  /** How many of `options` are checked (they come first). */
  checked: number;
  hidden: number;
}

/** Selected option values per field key. */
export type FilterValues = Readonly<Record<string, readonly string[]>>;

export interface FilterDialogResult {
  values: FilterValues;
  search: string;
}

let nextId = 0;

/**
 * "Filters" button that opens a dialog with an optional search field and a checkbox group per field
 * (or a single-choice toggle for fields with `single`).
 * Changes are a draft until Apply; Reset clears the draft. The button shows how many filters are active.
 * Composes Spartan dialog + checkbox + input-group.
 */
@Component({
  selector: 'ui-filter-dialog',
  imports: [
    NgIcon,
    HlmButtonImports,
    HlmCheckboxImports,
    HlmDialogImports,
    HlmInputGroupImports,
    HlmToggleGroupImports,
  ],
  providers: [provideIcons({ lucideListFilter, lucideSearch })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'inline-flex' },
  template: `
    <button
      hlmBtn
      variant="outline"
      size="sm"
      type="button"
      class="gap-1.5"
      [attr.aria-label]="buttonLabel()"
      (click)="openDialog()"
    >
      <ng-icon name="lucideListFilter" aria-hidden="true" />Filters
      @if (activeCount()) {
        <span
          class="bg-primary text-primary-foreground rounded-full px-1.5 text-xs leading-5 tabular-nums"
          >{{ activeCount() }}</span
        >
      }
    </button>

    <hlm-dialog [state]="open() ? 'open' : 'closed'" (closed)="open.set(false)">
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-lg">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>{{ title() }}</h3>
          <p hlmDialogDescription>Pick what to show. Nothing changes until you apply.</p>
        </hlm-dialog-header>

        <form
          class="grid max-h-[60vh] gap-5 overflow-y-auto"
          (submit)="$event.preventDefault(); apply()"
        >
          @if (searchEnabled()) {
            <div class="grid gap-2">
              <label [for]="uid + '-search'" class="text-sm font-medium">Search</label>
              <hlm-input-group class="h-9">
                <hlm-input-group-addon
                  ><ng-icon name="lucideSearch" aria-hidden="true"
                /></hlm-input-group-addon>
                <input
                  hlmInputGroupInput
                  type="search"
                  [id]="uid + '-search'"
                  [placeholder]="searchPlaceholder()"
                  [value]="draftSearch()"
                  (input)="setSearch($event)"
                />
              </hlm-input-group>
            </div>
          }

          @for (field of fields(); track field.key) {
            @if (field.single; as single) {
              <div class="grid gap-2">
                <span class="text-sm font-medium" [id]="uid + '-' + field.key + '-label'">{{
                  field.label
                }}</span>
                <hlm-toggle-group
                  type="single"
                  variant="outline"
                  size="sm"
                  class="flex-wrap justify-start"
                  [attr.aria-labelledby]="uid + '-' + field.key + '-label'"
                  [value]="draft()[field.key]?.[0] ?? single.defaultValue"
                  (valueChange)="choose(field.key, single.defaultValue, $event)"
                >
                  @for (option of field.options; track option.value) {
                    <button hlmToggleGroupItem [value]="option.value">
                      {{ option.label }}
                      @if (option.count !== undefined) {
                        <span class="text-muted-foreground text-xs tabular-nums">{{
                          option.count
                        }}</span>
                      }
                    </button>
                  }
                </hlm-toggle-group>
              </div>
            } @else {
              @let shown = visible()[field.key];
              <fieldset class="grid gap-2">
                <legend class="mb-2 text-sm font-medium">{{ field.label }}</legend>
                @if (field.searchable) {
                  <hlm-input-group class="h-8">
                    <hlm-input-group-addon
                      ><ng-icon name="lucideSearch" aria-hidden="true"
                    /></hlm-input-group-addon>
                    <input
                      hlmInputGroupInput
                      type="search"
                      [attr.aria-label]="'Search ' + field.label"
                      [attr.aria-controls]="uid + '-' + field.key + '-options'"
                      [placeholder]="'Find ' + field.label.toLowerCase() + '…'"
                      [value]="optionSearch()[field.key] ?? ''"
                      (input)="setOptionSearch(field.key, $event)"
                      (keydown.enter)="$event.preventDefault()"
                    />
                  </hlm-input-group>
                }
                <div
                  class="grid gap-x-4 gap-y-2 sm:grid-cols-2"
                  [id]="uid + '-' + field.key + '-options'"
                >
                  @for (option of shown.options; track option.value) {
                    <div class="flex items-center gap-2">
                      <hlm-checkbox
                        [inputId]="uid + '-' + field.key + '-' + option.value"
                        [checked]="isChecked(field.key, option.value)"
                        (checkedChange)="toggle(field.key, option.value, $event)"
                      />
                      <label
                        [for]="uid + '-' + field.key + '-' + option.value"
                        class="flex min-w-0 flex-1 cursor-pointer justify-between gap-2 text-sm"
                      >
                        <span class="truncate">{{ option.label }}</span>
                        @if (option.count !== undefined) {
                          <span class="text-muted-foreground text-xs tabular-nums">{{
                            option.count
                          }}</span>
                        }
                      </label>
                    </div>
                  }
                </div>
                @if (field.searchable) {
                  <p class="text-muted-foreground text-xs" aria-live="polite">
                    @if (optionSearch()[field.key]?.trim() && shown.options.length === shown.checked) {
                      No {{ field.label.toLowerCase() }} matches “{{ optionSearch()[field.key] }}”.
                    } @else if (shown.hidden) {
                      And {{ shown.hidden }} more: search to find them.
                    }
                  </p>
                }
              </fieldset>
            }
          }
        </form>

        <hlm-dialog-footer>
          <button
            hlmBtn
            variant="outline"
            type="button"
            [disabled]="!draftCount()"
            (click)="reset()"
          >
            Reset
          </button>
          <button hlmBtn type="button" (click)="apply()">Apply</button>
        </hlm-dialog-footer>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class FilterDialog {
  readonly fields = input.required<readonly FilterField[]>();
  /** Currently applied values. */
  readonly values = input<FilterValues>({});
  /** Currently applied search text. */
  readonly search = input('');
  /** Show a search field at the top of the dialog. */
  readonly searchEnabled = input(false);
  readonly searchPlaceholder = input('Search…');
  readonly title = input('Filters');
  /** Emits the new values and search on Apply. */
  readonly applied = output<FilterDialogResult>();

  protected readonly uid = `ui-filter-${nextId++}`;
  protected readonly open = signal(false);
  protected readonly draft = signal<FilterValues>({});
  protected readonly draftSearch = signal('');
  /** Search text per searchable field. */
  protected readonly optionSearch = signal<Readonly<Record<string, string>>>({});

  /** Per field: the options to show (all, unless the field is searchable). */
  protected readonly visible = computed<Readonly<Record<string, VisibleOptions>>>(() =>
    Object.fromEntries(
      this.fields().map((f) => [
        f.key,
        f.searchable
          ? this.searchOptions(f, this.draft()[f.key] ?? [], this.optionSearch()[f.key] ?? '')
          : { options: f.options, checked: 0, hidden: 0 },
      ]),
    ),
  );

  private readonly count = (values: FilterValues, search: string) =>
    Object.values(values).filter((v) => v.length > 0).length + (search.trim() ? 1 : 0);

  /** Number of fields (and search) with an applied filter. */
  protected readonly activeCount = computed(() => this.count(this.values(), this.search()));
  protected readonly draftCount = computed(() => this.count(this.draft(), this.draftSearch()));

  protected readonly buttonLabel = computed(() => {
    const n = this.activeCount();
    return n ? `Filters, ${n} active` : 'Filters';
  });

  protected openDialog(): void {
    this.draft.set({ ...this.values() });
    this.draftSearch.set(this.search());
    this.optionSearch.set({});
    this.open.set(true);
  }

  protected isChecked(key: string, value: string): boolean {
    return (this.draft()[key] ?? []).includes(value);
  }

  protected toggle(key: string, value: string, checked: boolean): void {
    this.draft.update((d) => {
      const current = d[key] ?? [];
      return {
        ...d,
        [key]: checked
          ? [...current.filter((v) => v !== value), value]
          : current.filter((v) => v !== value),
      };
    });
  }

  /** Single-choice field: the default is stored as `[]`; a deselect (null) is ignored. */
  protected choose(key: string, defaultValue: string, value: unknown): void {
    if (typeof value !== 'string') return;
    this.draft.update((d) => ({ ...d, [key]: value === defaultValue ? [] : [value] }));
  }

  protected setSearch(event: Event): void {
    this.draftSearch.set(event.target instanceof HTMLInputElement ? event.target.value : '');
  }

  protected setOptionSearch(key: string, event: Event): void {
    const text = event.target instanceof HTMLInputElement ? event.target.value : '';
    this.optionSearch.update((s) => ({ ...s, [key]: text }));
  }

  /**
   * A searchable field's options: the checked ones (always, in their order), then up to SEARCHABLE_FIELD_LIMIT of the
   * others whose label contains the search (case-insensitive), most items first.
   */
  private searchOptions(
    field: FilterField,
    checked: readonly string[],
    search: string,
  ): VisibleOptions {
    const q = search.trim().toLowerCase();
    const picked = field.options.filter((o) => checked.includes(o.value));
    const rest = field.options
      .filter((o) => !checked.includes(o.value) && (!q || o.label.toLowerCase().includes(q)))
      .sort((a, b) => (b.count ?? 0) - (a.count ?? 0));
    return {
      options: [...picked, ...rest.slice(0, SEARCHABLE_FIELD_LIMIT)],
      checked: picked.length,
      hidden: Math.max(0, rest.length - SEARCHABLE_FIELD_LIMIT),
    };
  }

  protected reset(): void {
    this.draft.set(Object.fromEntries(this.fields().map((f) => [f.key, []])));
    this.draftSearch.set('');
  }

  protected apply(): void {
    const values = Object.fromEntries(this.fields().map((f) => [f.key, this.draft()[f.key] ?? []]));
    this.applied.emit({ values, search: this.draftSearch().trim() });
    this.open.set(false);
  }
}
