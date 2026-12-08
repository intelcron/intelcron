import { ChangeDetectionStrategy, Component, input, output, signal } from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialogImports } from '@spartan-ng/helm/dialog';
import type { ObservableType } from '../../mock/query-detail';
import type { ConnectorId } from '../../mock/query-tree';
import { TrackedTypesField } from './tracked-types-field';

/** "Change" button + dialog to edit a Query's Tracked Observable types. Presentational: emits the new types on Save. */
@Component({
  selector: 'app-tracked-types-dialog',
  imports: [HlmButtonImports, HlmDialogImports, TrackedTypesField],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <button
      hlmBtn
      variant="link"
      size="sm"
      type="button"
      class="h-auto px-0"
      aria-label="Change tracked Observable types"
      (click)="openDialog()"
    >
      Change
    </button>
    <hlm-dialog [state]="open() ? 'open' : 'closed'" (closed)="open.set(false)">
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-xl">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Tracked Observable types</h3>
          <p hlmDialogDescription>Choose which Observable types count as new for this Query.</p>
        </hlm-dialog-header>
        <div class="max-h-[60vh] overflow-y-auto">
          <app-tracked-types-field [connector]="connector()" [(value)]="draft" />
        </div>
        <hlm-dialog-footer>
          <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
          <button hlmBtn type="button" (click)="save()">Save</button>
        </hlm-dialog-footer>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class TrackedTypesDialog {
  readonly connector = input.required<ConnectorId>();
  readonly value = input.required<readonly ObservableType[]>();
  readonly saved = output<ObservableType[]>();

  protected readonly open = signal(false);
  protected readonly draft = signal<readonly ObservableType[]>([]);

  protected openDialog(): void {
    this.draft.set(this.value());
    this.open.set(true);
  }

  protected save(): void {
    this.saved.emit([...this.draft()]);
    this.open.set(false);
  }
}
