import { ChangeDetectionStrategy, Component, output, signal, viewChild } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideFolderPlus } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { HlmSelectImports } from '@spartan-ng/helm/select';
import { HlmTextareaImports } from '@spartan-ng/helm/textarea';
import type { ApiError } from '../../data-access/unified-views-api';
import type { FolderPath } from '../queries/folder-paths';

export interface ViewEdit {
  name: string;
  /** '' for none. */
  description: string;
  /** '' for the top level. */
  folderId: string;
}

/**
 * Rename a Unified view, change its description or move it to another Folder. `open(edit, folders)`; emits `save` and stays open until
 * the parent calls `close()` or `fail(error)`; `newFolder` asks the parent to create a Folder, which it then
 * hands back with `useFolder(folders, id)`. Presentational.
 */
@Component({
  selector: 'app-edit-view-dialog',
  imports: [
    NgIcon,
    HlmButtonImports,
    HlmDialogImports,
    HlmInputImports,
    HlmLabelImports,
    HlmSelectImports,
    HlmTextareaImports,
  ],
  providers: [provideIcons({ lucideFolderPlus })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Edit Unified view</h3>
          <p hlmDialogDescription>Rename the view, describe it or move it to another Folder.</p>
        </hlm-dialog-header>
        <form class="grid gap-4" novalidate (submit)="$event.preventDefault(); submit()">
          <div class="grid gap-2">
            <label hlmLabel for="edit-view-name">Name</label>
            <input
              hlmInput
              id="edit-view-name"
              maxlength="100"
              autocomplete="off"
              [value]="name()"
              [attr.aria-invalid]="nameError() ? true : null"
              [attr.aria-describedby]="nameError() ? 'edit-view-name-error' : null"
              (input)="name.set($any($event.target).value)"
            />
            @if (nameError(); as message) {
              <p id="edit-view-name-error" class="text-destructive text-sm">{{ message }}</p>
            }
          </div>
          <div class="grid gap-2">
            <label hlmLabel for="edit-view-description"
              >Description <span class="text-muted-foreground font-normal">(optional)</span></label
            >
            <textarea
              hlmTextarea
              id="edit-view-description"
              rows="4"
              maxlength="2000"
              [value]="description()"
              [attr.aria-invalid]="descriptionError() ? true : null"
              [attr.aria-describedby]="descriptionError() ? 'edit-view-description-error' : null"
              (input)="description.set($any($event.target).value)"
            ></textarea>
            @if (descriptionError(); as message) {
              <p id="edit-view-description-error" class="text-destructive text-sm">{{ message }}</p>
            }
          </div>
          <div class="grid gap-2">
            <label hlmLabel for="edit-view-folder">Folder</label>
            <hlm-select
              [value]="folderId()"
              [itemToString]="folderLabel"
              (valueChange)="folderId.set($any($event) ?? '')"
            >
              <hlm-select-trigger buttonId="edit-view-folder" class="w-full">
                <hlm-select-value placeholder="No folder" />
              </hlm-select-trigger>
              <hlm-select-content *hlmSelectPortal>
                <hlm-select-item value="">No folder</hlm-select-item>
                @for (f of folders(); track f.id) {
                  <hlm-select-item [value]="f.id">{{ f.path }}</hlm-select-item>
                }
              </hlm-select-content>
            </hlm-select>
            <div>
              <button
                hlmBtn
                variant="link"
                size="sm"
                type="button"
                class="h-auto px-0"
                (click)="newFolder.emit()"
              >
                <ng-icon name="lucideFolderPlus" aria-hidden="true" />New folder…
              </button>
            </div>
          </div>
          @if (error()) {
            <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
          }
          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="busy()">
              {{ busy() ? 'Saving…' : 'Save' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class EditViewDialog {
  private readonly dialog = viewChild.required(HlmDialog);
  readonly save = output<ViewEdit>();
  readonly newFolder = output<void>();

  protected readonly name = signal('');
  protected readonly description = signal('');
  protected readonly folderId = signal('');
  protected readonly folders = signal<readonly FolderPath[]>([]);
  protected readonly nameError = signal('');
  protected readonly descriptionError = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  protected readonly folderLabel = (id: unknown): string =>
    this.folders().find((f) => f.id === id)?.path ?? 'No folder';

  open(edit: ViewEdit, folders: readonly FolderPath[]): void {
    this.name.set(edit.name);
    this.description.set(edit.description);
    this.folderId.set(edit.folderId);
    this.folders.set(folders);
    this.nameError.set('');
    this.descriptionError.set('');
    this.error.set('');
    this.busy.set(false);
    this.dialog().open();
  }

  /** Selects a Folder the parent just created. */
  useFolder(folders: readonly FolderPath[], id: string): void {
    this.folders.set(folders);
    this.folderId.set(id);
  }

  close(): void {
    this.busy.set(false);
    this.dialog().close();
  }

  fail(e: ApiError): void {
    this.busy.set(false);
    if (e.pointer === '/name') {
      this.nameError.set(e.message);
    } else if (e.pointer === '/description') {
      this.descriptionError.set(e.message);
    } else {
      this.error.set(e.message);
    }
  }

  protected submit(): void {
    const name = this.name().trim();
    this.nameError.set(name ? '' : 'Enter a name.');
    this.descriptionError.set('');
    this.error.set('');
    if (!name) {
      return;
    }
    this.busy.set(true);
    this.save.emit({ name, description: this.description().trim(), folderId: this.folderId() });
  }
}
