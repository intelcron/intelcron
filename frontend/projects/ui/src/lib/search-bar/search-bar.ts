import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  linkedSignal,
  output,
} from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideSearch } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmInputGroupImports } from '@spartan-ng/helm/input-group';
import { HlmSelectImports } from '@spartan-ng/helm/select';

/** One scope to search in, e.g. the Observable type IP. */
export interface SearchScope {
  value: string;
  label: string;
  /** Placeholder of the search input while this scope is chosen. */
  placeholder?: string;
}

/** A submitted search; an empty `query` clears the search. */
export interface SearchBarResult {
  scope: string;
  query: string;
}

let nextId = 0;

/**
 * Always-visible search bar: a scope select (e.g. an Observable type), a search input and a Search button. It emits
 * only on the button or Enter, never while typing, so each search is one request. Submitting an empty input emits
 * a cleared search. Composes Spartan select + input-group + button.
 */
@Component({
  selector: 'ui-search-bar',
  imports: [NgIcon, HlmButtonImports, HlmInputGroupImports, HlmSelectImports],
  providers: [provideIcons({ lucideSearch })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block' },
  template: `
    <form
      role="search"
      class="flex flex-wrap items-center gap-2"
      [attr.aria-label]="label()"
      (submit)="$event.preventDefault(); submit()"
    >
      <label class="sr-only" [for]="uid + '-scope'">{{ scopeLabel() }}</label>
      <hlm-select
        class="w-44"
        [value]="draftScope()"
        [itemToString]="scopeText"
        (valueChange)="setScope($event)"
      >
        <hlm-select-trigger class="w-full" [buttonId]="uid + '-scope'">
          <hlm-select-value />
        </hlm-select-trigger>
        <hlm-select-content *hlmSelectPortal>
          @for (s of scopes(); track s.value) {
            <hlm-select-item [value]="s.value">{{ s.label }}</hlm-select-item>
          }
        </hlm-select-content>
      </hlm-select>

      <label class="sr-only" [for]="uid + '-query'">{{ inputLabel() }}</label>
      <hlm-input-group class="h-9 min-w-48 flex-1">
        <hlm-input-group-addon
          ><ng-icon name="lucideSearch" aria-hidden="true"
        /></hlm-input-group-addon>
        <input
          hlmInputGroupInput
          type="search"
          autocomplete="off"
          [id]="uid + '-query'"
          [placeholder]="placeholder()"
          [value]="draftQuery()"
          (input)="setQuery($event)"
        />
      </hlm-input-group>

      <button hlmBtn type="submit" size="sm" class="h-9">Search</button>
    </form>
  `,
})
export class SearchBar {
  protected readonly uid = `ui-search-bar-${nextId++}`;

  /** The scopes to choose from; the first is the default. */
  readonly scopes = input.required<readonly SearchScope[]>();
  /** The applied scope (default: the first scope). */
  readonly scope = input<string | undefined>(undefined);
  /** The applied search text. */
  readonly query = input('');
  /** Accessible name of the search region. */
  readonly label = input('Search');
  /** Accessible name of the scope select. */
  readonly scopeLabel = input('Search in');

  /** Emits the chosen scope and the trimmed text on the button or Enter. */
  readonly searched = output<SearchBarResult>();

  protected readonly draftScope = linkedSignal(() => this.scope() ?? this.scopes()[0]?.value ?? '');
  protected readonly draftQuery = linkedSignal(() => this.query());

  private readonly chosen = computed(() =>
    this.scopes().find((s) => s.value === this.draftScope()),
  );
  protected readonly placeholder = computed(() => this.chosen()?.placeholder ?? 'Search…');
  protected readonly inputLabel = computed(() =>
    this.chosen() ? `Search ${this.chosen()?.label}` : 'Search',
  );

  protected readonly scopeText = (value: unknown): string =>
    this.scopes().find((s) => s.value === value)?.label ?? '';

  protected setScope(value: unknown): void {
    if (typeof value === 'string') {
      this.draftScope.set(value);
    }
  }

  protected setQuery(event: Event): void {
    this.draftQuery.set((event.target as HTMLInputElement).value);
  }

  protected submit(): void {
    this.searched.emit({ scope: this.draftScope(), query: this.draftQuery().trim() });
  }
}
