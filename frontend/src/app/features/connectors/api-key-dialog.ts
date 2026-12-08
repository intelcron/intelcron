import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  inject,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import type { ApiError } from '../../data-access/connectors-api';

export interface ApiKeyTarget {
  connectorName: string;
  /** Your own key (true) or the Organization's (false). */
  personal: boolean;
  replacing: boolean;
}

/**
 * Enter an API key for a Connector. `open(target)`; emits `save` and stays open until the parent calls
 * `close()` or `fail(error)`. The key is never shown again: only its last 4 characters. Presentational.
 */
@Component({
  selector: 'app-api-key-dialog',
  imports: [HlmButtonImports, HlmDialogImports, HlmInputImports, HlmLabelImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog (closed)="key.set('')">
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>
            {{ target()?.replacing ? 'Replace' : 'Set' }}
            {{ target()?.personal ? 'your' : 'the Organization' }} {{ target()?.connectorName }}
            API key
          </h3>
          <p hlmDialogDescription>
            @if (target()?.personal) {
              Your Runs and Test searches on {{ target()?.connectorName }} use this key instead of
              the Organization key.
            } @else {
              Runs and Test searches on {{ target()?.connectorName }} use this key, unless someone
              set their own.
            }
            It is stored encrypted and never shown again; only its last 4 characters are.
          </p>
        </hlm-dialog-header>
        <form class="grid gap-4" novalidate (submit)="$event.preventDefault(); submit()">
          <div class="grid gap-2">
            <label hlmLabel for="api-key-input">API key</label>
            <input
              hlmInput
              id="api-key-input"
              type="password"
              autocomplete="off"
              spellcheck="false"
              [value]="key()"
              (input)="key.set(valueOf($event)); error.set('')"
              [attr.aria-invalid]="error() ? 'true' : null"
              [attr.aria-describedby]="error() ? 'api-key-error' : null"
            />
            @if (error()) {
              <p id="api-key-error" role="alert" class="text-destructive text-sm">{{ error() }}</p>
            }
          </div>
          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="busy() || !key().trim()">
              {{ busy() ? 'Saving…' : 'Save key' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class ApiKeyDialog {
  private readonly document = inject(DOCUMENT);
  private readonly dialog = viewChild.required(HlmDialog);
  readonly save = output<string>();

  protected readonly target = signal<ApiKeyTarget | null>(null);
  protected readonly key = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  open(target: ApiKeyTarget): void {
    this.target.set(target);
    this.key.set('');
    this.error.set('');
    this.busy.set(false);
    this.dialog().open();
  }

  close(): void {
    this.busy.set(false);
    this.key.set('');
    this.dialog().close();
  }

  fail(e: ApiError): void {
    this.busy.set(false);
    this.error.set(e.message);
    this.document.getElementById('api-key-input')?.focus();
  }

  protected submit(): void {
    if (!this.key().trim()) {
      return;
    }
    this.busy.set(true);
    this.save.emit(this.key());
  }

  protected valueOf(event: Event): string {
    return (event.target as HTMLInputElement).value;
  }
}
