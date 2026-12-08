import { ChangeDetectionStrategy, Component, input, model, signal } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideX } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmInputImports } from '@spartan-ng/helm/input';

/**
 * Labels as removable chips plus a text field: Enter or comma adds, Backspace on an empty field
 * removes the last one. Suggestions via a native datalist. Two-way `value`. Presentational.
 * (Candidate for the ui library once a second screen needs it.)
 */
@Component({
  selector: 'app-label-input',
  imports: [NgIcon, HlmBadgeImports, HlmInputImports],
  providers: [provideIcons({ lucideX })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="space-y-2">
      @if (value().length) {
        <ul class="flex flex-wrap gap-1.5" aria-label="Selected Labels">
          @for (label of value(); track label) {
            <li>
              <span hlmBadge variant="secondary" class="gap-1 pe-1">
                {{ label }}
                <button
                  type="button"
                  class="hover:bg-background/60 rounded-sm p-0.5"
                  [attr.aria-label]="'Remove Label ' + label"
                  (click)="remove(label)"
                >
                  <ng-icon name="lucideX" size="12" aria-hidden="true" />
                </button>
              </span>
            </li>
          }
        </ul>
      }
      <input
        hlmInput
        class="w-full"
        [id]="inputId()"
        [attr.list]="inputId() + '-suggestions'"
        [attr.aria-describedby]="inputId() + '-hint'"
        autocomplete="off"
        placeholder="Add a Label, e.g. OT"
        [value]="draft()"
        (input)="setDraft($event)"
        (keydown)="onKeydown($event)"
        (blur)="commit()"
      />
      <datalist [id]="inputId() + '-suggestions'">
        @for (s of suggestions(); track s) {
          <option [value]="s"></option>
        }
      </datalist>
      <p [id]="inputId() + '-hint'" class="text-muted-foreground text-xs">
        Press Enter or comma to add a Label.
      </p>
    </div>
  `,
})
export class LabelInput {
  readonly value = model<readonly string[]>([]);
  readonly suggestions = input<readonly string[]>([]);
  /** Id of the text field (for the outer <label for>). */
  readonly inputId = input.required<string>();

  protected readonly draft = signal('');

  protected setDraft(event: Event): void {
    const text = event.target instanceof HTMLInputElement ? event.target.value : '';
    if (text.includes(',')) {
      text.split(',').forEach((part) => this.add(part));
      this.draft.set('');
      if (event.target instanceof HTMLInputElement) event.target.value = '';
    } else {
      this.draft.set(text);
    }
  }

  protected onKeydown(event: KeyboardEvent): void {
    if (event.key === 'Enter') {
      event.preventDefault();
      this.commit();
    } else if (event.key === 'Backspace' && !this.draft() && this.value().length) {
      this.value.update((labels) => labels.slice(0, -1));
    }
  }

  protected commit(): void {
    this.add(this.draft());
    this.draft.set('');
  }

  protected remove(label: string): void {
    this.value.update((labels) => labels.filter((l) => l !== label));
  }

  private add(raw: string): void {
    const label = raw.trim();
    if (label && !this.value().some((l) => l.toLowerCase() === label.toLowerCase())) {
      this.value.update((labels) => [...labels, label]);
    }
  }
}
