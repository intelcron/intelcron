import {
  ChangeDetectionStrategy,
  Component,
  computed,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import type { ApiError } from '../../data-access/assets-api';

/** The Assets to delete: their ids and, for one, its value (for the title). */
export interface AssetsToDelete {
  ids: readonly string[];
  value?: string;
}

/**
 * Confirm deleting one or more Assets, permanently. `open({ ids, value })`; emits `confirm` and stays open until
 * the parent calls `close()` or `fail(error)`. Presentational.
 */
@Component({
  selector: 'app-delete-assets-dialog',
  imports: [HlmButtonImports, HlmDialogImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Delete {{ title() }}?</h3>
          <p hlmDialogDescription>
            Observables no longer match {{ count() === 1 ? 'it' : 'them' }}; Alerts that already
            fired stay. This cannot be undone.
          </p>
        </hlm-dialog-header>
        @if (error()) {
          <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
        }
        <hlm-dialog-footer>
          <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
          <button hlmBtn variant="destructive" type="button" [disabled]="busy()" (click)="submit()">
            {{
              busy()
                ? 'Deleting…'
                : count() === 1
                  ? 'Delete Asset'
                  : 'Delete ' + count() + ' Assets'
            }}
          </button>
        </hlm-dialog-footer>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class DeleteAssetsDialog {
  private readonly dialog = viewChild.required(HlmDialog);
  readonly confirm = output<AssetsToDelete>();

  private readonly target = signal<AssetsToDelete>({ ids: [] });
  protected readonly count = computed(() => this.target().ids.length);
  protected readonly title = computed(() => {
    const t = this.target();
    return t.ids.length === 1 && t.value ? t.value : `${t.ids.length} Assets`;
  });
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  open(target: AssetsToDelete): void {
    this.target.set(target);
    this.error.set('');
    this.busy.set(false);
    this.dialog().open();
  }

  close(): void {
    this.busy.set(false);
    this.dialog().close();
  }

  fail(e: ApiError): void {
    this.busy.set(false);
    this.error.set(e.message);
  }

  protected submit(): void {
    if (this.count()) {
      this.busy.set(true);
      this.confirm.emit(this.target());
    }
  }
}
