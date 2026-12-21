import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DOCUMENT,
  inject,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCheckboxImports } from '@spartan-ng/helm/checkbox';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { HlmTextareaImports } from '@spartan-ng/helm/textarea';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import {
  ASSET_TYPE_LABELS,
  type ApiError,
  type Asset,
  type AssetType,
} from '../../data-access/assets-api';
import { LabelInput } from '../queries/label-input';

/** What the dialog asks to save: a new Asset (no id) or the new state of one. */
export interface AssetRequest {
  id?: string;
  type: AssetType;
  value: string;
  organization: string;
  description: string;
  labels: string[];
  silenced: boolean;
}

const TYPES = Object.keys(ASSET_TYPE_LABELS) as AssetType[];

const VALUE_HINTS: Record<AssetType, string> = {
  ip: 'One IPv4 or IPv6 address.',
  'ip-range': 'From the start to the end address, both IPv4 or both IPv6.',
  domain: 'Matched exactly: add each subdomain as its own Asset.',
};

/**
 * Add or edit an Asset: type, value (an IP range as start and end), organization, description, Labels and silenced.
 * `open()` or `open(asset)`; emits `save` and stays open until the parent calls `close()` or `fail(error)`, which
 * shows a server error at its field. Presentational.
 */
@Component({
  selector: 'app-asset-dialog',
  imports: [
    HlmButtonImports,
    HlmCheckboxImports,
    HlmDialogImports,
    HlmInputImports,
    HlmLabelImports,
    HlmTextareaImports,
    HlmToggleGroupImports,
    LabelInput,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-lg">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>{{ editing() ? 'Edit Asset' : 'Add an Asset' }}</h3>
          <p hlmDialogDescription>
            Observables that match an Asset are marked, and can raise Asset hit Alerts.
          </p>
        </hlm-dialog-header>
        <form class="grid gap-4" novalidate (submit)="$event.preventDefault(); submit()">
          <div class="grid gap-2">
            <span hlmLabel id="asset-type-label">Type</span>
            <hlm-toggle-group
              type="single"
              variant="outline"
              size="sm"
              aria-labelledby="asset-type-label"
              [value]="type()"
              (valueChange)="setType($event)"
            >
              @for (t of types; track t) {
                <button hlmToggleGroupItem [value]="t">{{ typeLabels[t] }}</button>
              }
            </hlm-toggle-group>
          </div>

          @if (type() === 'ip-range') {
            <fieldset class="grid gap-2" aria-describedby="asset-value-hint">
              <legend class="mb-2 text-sm font-medium">Range</legend>
              <div class="grid grid-cols-[1fr_auto_1fr] items-center gap-2">
                <label class="sr-only" for="asset-start">Start address</label>
                <input
                  hlmInput
                  id="asset-start"
                  class="font-mono"
                  autocomplete="off"
                  placeholder="192.0.2.0"
                  [value]="start()"
                  (input)="start.set(valueOf($event)); valueError.set('')"
                  [attr.aria-invalid]="valueError() ? 'true' : null"
                />
                <span aria-hidden="true" class="text-muted-foreground">–</span>
                <label class="sr-only" for="asset-end">End address</label>
                <input
                  hlmInput
                  id="asset-end"
                  class="font-mono"
                  autocomplete="off"
                  placeholder="192.0.2.255"
                  [value]="end()"
                  (input)="end.set(valueOf($event)); valueError.set('')"
                  [attr.aria-invalid]="valueError() ? 'true' : null"
                />
              </div>
              <p
                id="asset-value-hint"
                class="text-xs"
                [class.text-destructive]="valueError()"
                [class.text-muted-foreground]="!valueError()"
              >
                {{ valueError() || hints[type()] }}
              </p>
            </fieldset>
          } @else {
            <div class="grid gap-2">
              <label hlmLabel for="asset-value">{{
                type() === 'ip' ? 'IP address' : 'Domain'
              }}</label>
              <input
                hlmInput
                id="asset-value"
                class="font-mono"
                autocomplete="off"
                maxlength="300"
                [placeholder]="type() === 'ip' ? '192.0.2.10' : 'mail.example.org'"
                [value]="value()"
                (input)="value.set(valueOf($event)); valueError.set('')"
                [attr.aria-invalid]="valueError() ? 'true' : null"
                aria-describedby="asset-value-hint"
              />
              <p
                id="asset-value-hint"
                class="text-xs"
                [class.text-destructive]="valueError()"
                [class.text-muted-foreground]="!valueError()"
              >
                {{ valueError() || hints[type()] }}
              </p>
            </div>
          }

          <div class="grid gap-2">
            <label hlmLabel for="asset-organization">Organization</label>
            <input
              hlmInput
              id="asset-organization"
              autocomplete="off"
              maxlength="200"
              list="asset-organization-suggestions"
              placeholder="e.g. Acme Inc."
              [value]="organization()"
              (input)="organization.set(valueOf($event)); organizationError.set('')"
              [attr.aria-invalid]="organizationError() ? 'true' : null"
              aria-describedby="asset-organization-hint"
            />
            <datalist id="asset-organization-suggestions">
              @for (o of organizations(); track o) {
                <option [value]="o"></option>
              }
            </datalist>
            <p
              id="asset-organization-hint"
              class="text-xs"
              [class.text-destructive]="organizationError()"
              [class.text-muted-foreground]="!organizationError()"
            >
              {{ organizationError() || 'Whose Asset it is; shown in Asset hit messages.' }}
            </p>
          </div>

          <div class="grid gap-2">
            <label hlmLabel for="asset-description"
              >Description <span class="text-muted-foreground font-normal">(optional)</span></label
            >
            <textarea
              hlmTextarea
              id="asset-description"
              rows="3"
              maxlength="2000"
              [value]="description()"
              [attr.aria-invalid]="descriptionError() ? 'true' : null"
              [attr.aria-describedby]="descriptionError() ? 'asset-description-error' : null"
              (input)="description.set(valueOf($event)); descriptionError.set('')"
            ></textarea>
            @if (descriptionError(); as message) {
              <p id="asset-description-error" class="text-destructive text-sm">{{ message }}</p>
            }
          </div>

          <div class="grid gap-2">
            <label hlmLabel for="asset-labels"
              >Labels <span class="text-muted-foreground font-normal">(optional)</span></label
            >
            <app-label-input
              inputId="asset-labels"
              [(value)]="labels"
              [suggestions]="labelSuggestions()"
            />
          </div>

          <div class="flex items-start gap-3">
            <hlm-checkbox
              class="mt-0.5"
              inputId="asset-silenced"
              [checked]="silenced()"
              (checkedChange)="silenced.set($event)"
              aria-describedby="asset-silenced-hint"
            />
            <div class="grid gap-0.5">
              <label hlmLabel for="asset-silenced">Silenced</label>
              <p id="asset-silenced-hint" class="text-muted-foreground text-xs">
                Still matches Observables, but raises no Asset hit Alerts.
              </p>
            </div>
          </div>

          @if (error()) {
            <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
          }
          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="busy()">
              {{ busy() ? 'Saving…' : editing() ? 'Save changes' : 'Add Asset' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class AssetDialog {
  private readonly document = inject(DOCUMENT);
  private readonly dialog = viewChild.required(HlmDialog);
  /** Organization names in use, as suggestions (so "Acme Inc." and "ACME inc" do not drift apart). */
  readonly organizations = input<readonly string[]>([]);
  /** Labels in use on Assets and Queries, as suggestions. */
  readonly labelSuggestions = input<readonly string[]>([]);
  readonly save = output<AssetRequest>();

  protected readonly types = TYPES;
  protected readonly typeLabels = ASSET_TYPE_LABELS;
  protected readonly hints = VALUE_HINTS;

  private readonly id = signal<string | undefined>(undefined);
  protected readonly editing = computed(() => !!this.id());
  protected readonly type = signal<AssetType>('ip');
  protected readonly value = signal('');
  protected readonly start = signal('');
  protected readonly end = signal('');
  protected readonly organization = signal('');
  protected readonly description = signal('');
  protected readonly labels = signal<readonly string[]>([]);
  protected readonly silenced = signal(false);
  protected readonly valueError = signal('');
  protected readonly organizationError = signal('');
  protected readonly descriptionError = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  open(asset?: Asset): void {
    this.id.set(asset?.id);
    this.type.set(asset?.type ?? 'ip');
    const [start = '', end = ''] = asset?.type === 'ip-range' ? asset.value.split('-') : [];
    this.value.set(asset?.type === 'ip-range' ? '' : (asset?.value ?? ''));
    this.start.set(start);
    this.end.set(end);
    this.organization.set(asset?.organization ?? '');
    this.description.set(asset?.description ?? '');
    this.labels.set(asset?.labels ?? []);
    this.silenced.set(asset?.silenced ?? false);
    this.valueError.set('');
    this.organizationError.set('');
    this.descriptionError.set('');
    this.error.set('');
    this.busy.set(false);
    this.dialog().open();
  }

  close(): void {
    this.busy.set(false);
    this.dialog().close();
  }

  /** Shows a server error on the field it points at, else under the form. */
  fail(e: ApiError): void {
    this.busy.set(false);
    switch (e.pointer) {
      case '/value':
        this.valueError.set(e.message);
        this.focus(this.type() === 'ip-range' ? 'asset-start' : 'asset-value');
        break;
      case '/organization':
        this.organizationError.set(e.message);
        this.focus('asset-organization');
        break;
      case '/description':
        this.descriptionError.set(e.message);
        this.focus('asset-description');
        break;
      default:
        this.error.set(e.message);
    }
  }

  protected setType(value: unknown): void {
    if (TYPES.includes(value as AssetType)) {
      this.type.set(value as AssetType);
      this.valueError.set('');
    }
  }

  protected submit(): void {
    const type = this.type();
    const value =
      type === 'ip-range' ? `${this.start().trim()}-${this.end().trim()}` : this.value().trim();
    const missingValue = type === 'ip-range' ? !this.start().trim() || !this.end().trim() : !value;
    if (missingValue) {
      this.valueError.set(
        type === 'ip-range'
          ? 'Enter the start and end address.'
          : type === 'ip'
            ? 'Enter an IP address.'
            : 'Enter a domain.',
      );
      this.focus(type === 'ip-range' ? 'asset-start' : 'asset-value');
      return;
    }
    const organization = this.organization().trim();
    if (!organization) {
      this.organizationError.set('Enter the organization the Asset belongs to.');
      this.focus('asset-organization');
      return;
    }
    this.error.set('');
    this.busy.set(true);
    this.save.emit({
      id: this.id(),
      type,
      value,
      organization,
      description: this.description().trim(),
      labels: [...this.labels()],
      silenced: this.silenced(),
    });
  }

  protected valueOf(event: Event): string {
    return (event.target as HTMLInputElement | HTMLTextAreaElement).value;
  }

  private focus(id: string): void {
    this.document.getElementById(id)?.focus();
  }
}
