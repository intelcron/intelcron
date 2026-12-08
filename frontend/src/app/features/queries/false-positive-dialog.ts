import { ChangeDetectionStrategy, Component, output, signal, viewChild } from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCheckboxImports } from '@spartan-ng/helm/checkbox';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { HlmTextareaImports } from '@spartan-ng/helm/textarea';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import { FP_REASON_LABELS, type FalsePositiveReason } from '../../mock/false-positives';

export interface FalsePositiveInput {
  reason: FalsePositiveReason;
  note: string;
  orgWide: boolean;
}

let nextId = 0;
const REASONS = Object.keys(FP_REASON_LABELS) as FalsePositiveReason[];

/**
 * "Mark as false positive" dialog: reason, optional note, and an opt-in to apply it to all Queries.
 * Opened by the parent with `open(count)`; emits the input on confirm. Presentational.
 */
@Component({
  selector: 'app-false-positive-dialog',
  imports: [
    HlmButtonImports,
    HlmCheckboxImports,
    HlmDialogImports,
    HlmLabelImports,
    HlmTextareaImports,
    HlmToggleGroupImports,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-lg">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>
            Mark {{ count() === 1 ? '1 Observable' : count() + ' Observables' }} as false positive
          </h3>
          <p hlmDialogDescription>
            False positives stay stored and listed, but no longer count as New Observables and never
            trigger New hit or Asset hit Alerts. You can undo this at any time.
          </p>
        </hlm-dialog-header>

        <form class="grid gap-5" (submit)="$event.preventDefault(); confirm()">
          <div class="grid gap-2">
            <span hlmLabel [id]="uid + '-reason-label'">Reason</span>
            <hlm-toggle-group
              spacing="1"
              type="single"
              variant="outline"
              size="sm"
              class="flex-wrap justify-start"
              [attr.aria-labelledby]="uid + '-reason-label'"
              [value]="reason()"
              (valueChange)="setReason($event)"
            >
              @for (r of reasons; track r) {
                <button hlmToggleGroupItem [value]="r">{{ labels[r] }}</button>
              }
            </hlm-toggle-group>
          </div>

          <div class="grid gap-2">
            <label hlmLabel [for]="uid + '-note'"
              >Note <span class="text-muted-foreground font-normal">(optional)</span></label
            >
            <textarea
              hlmTextarea
              rows="2"
              [id]="uid + '-note'"
              placeholder="e.g. Banner matches, but it is a different product line."
              [value]="note()"
              (input)="note.set(valueOf($event))"
            ></textarea>
          </div>

          <div class="flex items-start gap-2">
            <hlm-checkbox
              class="mt-0.5"
              [inputId]="uid + '-org'"
              [checked]="orgWide()"
              (checkedChange)="orgWide.set($event)"
            />
            <label [for]="uid + '-org'" class="cursor-pointer space-y-0.5">
              <span class="block text-sm font-medium">Apply to all Queries</span>
              <span class="text-muted-foreground block text-xs">
                For Observables that are never a real hit, such as honeypots or your own scanners.
                Otherwise only this Query is affected.
              </span>
            </label>
          </div>

          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit">Mark as false positive</button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class FalsePositiveDialog {
  private readonly dialog = viewChild.required(HlmDialog);
  readonly confirmed = output<FalsePositiveInput>();

  protected readonly uid = `fp-${nextId++}`;
  protected readonly reasons = REASONS;
  protected readonly labels = FP_REASON_LABELS;
  protected readonly count = signal(1);
  protected readonly reason = signal<FalsePositiveReason>('not-target');
  protected readonly note = signal('');
  protected readonly orgWide = signal(false);

  open(count: number): void {
    this.count.set(count);
    this.reason.set('not-target');
    this.note.set('');
    this.orgWide.set(false);
    this.dialog().open();
  }

  protected valueOf(event: Event): string {
    return event.target instanceof HTMLTextAreaElement ? event.target.value : '';
  }

  protected setReason(value: unknown): void {
    const r = REASONS.find((x) => x === value);
    if (r) this.reason.set(r);
  }

  protected confirm(): void {
    this.confirmed.emit({ reason: this.reason(), note: this.note(), orgWide: this.orgWide() });
    this.dialog().close();
  }
}
