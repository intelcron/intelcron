import {
  ChangeDetectionStrategy,
  Component,
  computed,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideDownload } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import {
  type ApiError,
  AssetImportRefused,
  type AssetRowError,
} from '../../data-access/assets-api';

/** The largest file the server takes (docs/api: POST /assets/import). */
export const MAX_UPLOAD_BYTES = 32 * 1024 * 1024;

/**
 * Upload Assets as CSV (docs/PRODUCT.md: Asset): pick a file, see the format, download the sample. Emits `upload`
 * with the file's text and stays open until the parent calls `close()` or `fail(error)`; a refused file lists its
 * bad lines (nothing was saved). Presentational.
 */
@Component({
  selector: 'app-upload-assets-dialog',
  imports: [NgIcon, HlmButtonImports, HlmDialogImports],
  providers: [provideIcons({ lucideDownload })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-lg">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Upload Assets</h3>
          <p hlmDialogDescription>
            Adds new Assets and updates those whose type and value already exist; nothing is
            deleted. When any line is invalid, nothing is saved.
          </p>
        </hlm-dialog-header>

        <div class="space-y-3 text-sm">
          <p class="text-muted-foreground">
            Columns <code class="font-mono">type</code> (<code class="font-mono">ip</code>,
            <code class="font-mono">ip-range</code> or <code class="font-mono">domain</code>),
            <code class="font-mono">value</code> (a range as
            <code class="font-mono">start-end</code>), <code class="font-mono">organization</code>,
            and optionally <code class="font-mono">description</code>,
            <code class="font-mono">labels</code> (comma-separated in one quoted field) and
            <code class="font-mono">silenced</code> (true or false). At most 100,000 lines.
          </p>
          <button
            hlmBtn
            variant="link"
            size="sm"
            type="button"
            class="h-auto px-0"
            (click)="sample.emit()"
          >
            <ng-icon name="lucideDownload" aria-hidden="true" />Download sample CSV
          </button>

          <div class="space-y-1.5">
            <label for="assets-file" class="font-medium">CSV file</label>
            <input
              #file
              id="assets-file"
              type="file"
              accept=".csv,text/csv"
              aria-describedby="assets-file-hint"
              class="border-input file:text-foreground block w-full rounded-md border px-3 py-1.5 file:me-3 file:border-0 file:bg-transparent file:font-medium"
              (change)="pick(file.files)"
            />
            <p id="assets-file-hint" class="text-muted-foreground text-xs">
              UTF-8, with a header line; Excel's "CSV UTF-8" works.
            </p>
          </div>

          @if (error()) {
            <div role="alert" class="space-y-2">
              <p class="text-destructive">{{ error() }}</p>
              @if (rows().length) {
                <ul
                  class="bg-muted/50 max-h-56 space-y-1 overflow-y-auto rounded-md border p-2 text-xs"
                  aria-label="Lines with errors"
                >
                  @for (row of rows(); track $index) {
                    <li>
                      <span class="font-medium">{{ rowLabel(row) }}:</span> {{ row.detail }}
                    </li>
                  }
                </ul>
              }
            </div>
          }
        </div>

        <hlm-dialog-footer>
          <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
          <button hlmBtn type="button" [disabled]="!fileName() || busy()" (click)="submit()">
            {{ busy() ? 'Uploading…' : 'Upload' }}
          </button>
        </hlm-dialog-footer>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class UploadAssetsDialog {
  private readonly dialog = viewChild.required(HlmDialog);
  /** The file's text, to send to POST /assets/import. */
  readonly upload = output<string>();
  /** Download the sample CSV. */
  readonly sample = output();

  private readonly file = signal<File | null>(null);
  protected readonly fileName = computed(() => this.file()?.name ?? '');
  protected readonly error = signal('');
  protected readonly rows = signal<readonly AssetRowError[]>([]);
  protected readonly busy = signal(false);

  open(): void {
    this.file.set(null);
    this.clearError();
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
    this.rows.set(e instanceof AssetImportRefused ? e.rows : []);
  }

  protected pick(files: FileList | null): void {
    this.clearError();
    const f = files?.item(0) ?? null;
    if (f && f.size > MAX_UPLOAD_BYTES) {
      this.file.set(null);
      this.error.set('A file is at most 32 MiB; split it and upload the parts.');
      return;
    }
    this.file.set(f);
  }

  protected async submit(): Promise<void> {
    const f = this.file();
    if (!f) {
      return;
    }
    this.clearError();
    this.busy.set(true);
    try {
      this.upload.emit(await f.text());
    } catch {
      this.busy.set(false);
      this.error.set('The file could not be read. Pick it again.');
    }
  }

  protected rowLabel(row: AssetRowError): string {
    return row.column ? `Line ${row.line}, ${row.column}` : `Line ${row.line}`;
  }

  private clearError(): void {
    this.error.set('');
    this.rows.set([]);
  }
}
