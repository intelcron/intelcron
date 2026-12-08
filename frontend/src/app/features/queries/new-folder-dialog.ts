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
import type { ApiError } from '../../data-access/queries-api';
import type { FolderPath } from './folder-paths';

export interface NewFolderRequest {
  name: string;
  parentId: string | null;
}

/**
 * Create a Folder (Organization-wide), at the top level or inside another Folder. `open(folders)`; emits
 * `create` and stays open until the parent calls `close()` or `fail(error)`. Presentational.
 */
@Component({
  selector: 'app-new-folder-dialog',
  imports: [HlmButtonImports, HlmDialogImports, HlmInputImports, HlmLabelImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>New folder</h3>
          <p hlmDialogDescription>
            Folders are shared: everybody in the Organization sees the same tree.
          </p>
        </hlm-dialog-header>
        <form class="grid gap-4" novalidate (submit)="$event.preventDefault(); submit()">
          <div class="grid gap-2">
            <label hlmLabel for="new-folder-name">Name</label>
            <input
              hlmInput
              id="new-folder-name"
              autocomplete="off"
              maxlength="100"
              [value]="name()"
              (input)="name.set(valueOf($event)); error.set('')"
              [attr.aria-invalid]="error() ? 'true' : null"
              [attr.aria-describedby]="error() ? 'new-folder-error' : null"
            />
            @if (error()) {
              <p id="new-folder-error" role="alert" class="text-destructive text-sm">
                {{ error() }}
              </p>
            }
          </div>
          <div class="grid gap-2">
            <label hlmLabel for="new-folder-parent">Inside</label>
            <select
              id="new-folder-parent"
              class="border-input bg-background h-9 rounded-md border px-3 text-sm"
              [value]="parentId()"
              (change)="parentId.set(valueOf($event))"
            >
              <option value="">Top level</option>
              @for (f of folders(); track f.id) {
                <option [value]="f.id">{{ f.path }}</option>
              }
            </select>
          </div>
          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="busy() || !name().trim()">
              {{ busy() ? 'Creating…' : 'Create folder' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class NewFolderDialog {
  private readonly document = inject(DOCUMENT);
  private readonly dialog = viewChild.required(HlmDialog);
  readonly create = output<NewFolderRequest>();

  protected readonly folders = signal<readonly FolderPath[]>([]);
  protected readonly name = signal('');
  protected readonly parentId = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  open(folders: readonly FolderPath[], parentId = ''): void {
    this.folders.set(folders);
    this.name.set('');
    this.parentId.set(parentId);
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
    this.document.getElementById('new-folder-name')?.focus();
  }

  protected submit(): void {
    if (!this.name().trim()) {
      return;
    }
    this.busy.set(true);
    this.create.emit({ name: this.name().trim(), parentId: this.parentId() || null });
  }

  protected valueOf(event: Event): string {
    return (event.target as HTMLInputElement | HTMLSelectElement).value;
  }
}
