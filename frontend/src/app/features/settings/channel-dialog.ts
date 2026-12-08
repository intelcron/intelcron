import {
  ChangeDetectionStrategy,
  Component,
  computed,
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
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import type { ApiError, Channel, ChannelKind } from '../../data-access/channels-api';
import {
  CHANNEL_HINTS,
  CHANNEL_KIND_LABELS,
  CHANNEL_PLACEHOLDERS,
  validateChannelTarget,
} from '../../mock/alert-rules';

/** What the dialog asks to save: a new Channel (no id) or changes to one. */
export interface ChannelRequest {
  id?: string;
  name: string;
  kind: ChannelKind;
  target: string;
}

const KINDS = Object.keys(CHANNEL_KIND_LABELS) as ChannelKind[];

/**
 * Add or edit a Channel: name, kind and destination (with the kind's hint and format check). `open()` or
 * `open(channel)`; emits `save` and stays open until the parent calls `close()` or `fail(error)`. Presentational.
 */
@Component({
  selector: 'app-channel-dialog',
  imports: [
    HlmButtonImports,
    HlmDialogImports,
    HlmInputImports,
    HlmLabelImports,
    HlmToggleGroupImports,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>{{ editing() ? 'Edit Channel' : 'Add a Channel' }}</h3>
          <p hlmDialogDescription>
            Alert rules send to a Channel. After saving, use Test to check that messages arrive.
          </p>
        </hlm-dialog-header>
        <form class="grid gap-4" novalidate (submit)="$event.preventDefault(); submit()">
          <div class="grid gap-2">
            <label hlmLabel for="channel-name">Name</label>
            <input
              hlmInput
              id="channel-name"
              autocomplete="off"
              maxlength="100"
              placeholder="e.g. CTI team on Slack"
              [value]="name()"
              (input)="name.set(valueOf($event)); nameError.set('')"
              [attr.aria-invalid]="nameError() ? 'true' : null"
              [attr.aria-describedby]="nameError() ? 'channel-name-error' : null"
            />
            @if (nameError()) {
              <p id="channel-name-error" class="text-destructive text-sm">{{ nameError() }}</p>
            }
          </div>
          <div class="grid gap-2">
            <span hlmLabel id="channel-kind-label">Kind</span>
            <hlm-toggle-group
              type="single"
              variant="outline"
              size="sm"
              aria-labelledby="channel-kind-label"
              [value]="kind()"
              (valueChange)="setKind($event)"
            >
              @for (k of kinds; track k) {
                <button hlmToggleGroupItem [value]="k">{{ kindLabels[k] }}</button>
              }
            </hlm-toggle-group>
          </div>
          <div class="grid gap-2">
            <label hlmLabel for="channel-target">{{ targetLabel() }}</label>
            <input
              hlmInput
              id="channel-target"
              autocomplete="off"
              [type]="kind() === 'email' ? 'email' : 'text'"
              [class.font-mono]="kind() !== 'email'"
              [placeholder]="placeholders[kind()]"
              [value]="target()"
              (input)="target.set(valueOf($event)); targetError.set('')"
              [attr.aria-invalid]="targetError() ? 'true' : null"
              aria-describedby="channel-target-hint"
            />
            <p
              id="channel-target-hint"
              class="text-xs"
              [class.text-destructive]="targetError()"
              [class.text-muted-foreground]="!targetError()"
            >
              {{ targetError() || hints[kind()] }}
            </p>
          </div>
          @if (error()) {
            <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
          }
          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="busy()">
              {{ busy() ? 'Saving…' : editing() ? 'Save changes' : 'Add Channel' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class ChannelDialog {
  private readonly document = inject(DOCUMENT);
  private readonly dialog = viewChild.required(HlmDialog);
  readonly save = output<ChannelRequest>();

  protected readonly kinds = KINDS;
  protected readonly kindLabels = CHANNEL_KIND_LABELS;
  protected readonly placeholders = CHANNEL_PLACEHOLDERS;
  protected readonly hints = CHANNEL_HINTS;

  private readonly id = signal<string | undefined>(undefined);
  protected readonly editing = computed(() => !!this.id());
  protected readonly name = signal('');
  protected readonly kind = signal<ChannelKind>('slack');
  protected readonly target = signal('');
  protected readonly nameError = signal('');
  protected readonly targetError = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly targetLabel = computed(
    () =>
      ({ email: 'Email address', slack: 'Slack channel', mattermost: 'Mattermost channel id' })[
        this.kind()
      ],
  );

  open(channel?: Channel): void {
    this.id.set(channel?.id);
    this.name.set(channel?.name ?? '');
    this.kind.set(channel?.kind ?? 'slack');
    this.target.set(channel?.target ?? '');
    this.nameError.set('');
    this.targetError.set('');
    this.error.set('');
    this.busy.set(false);
    this.dialog().open();
  }

  close(): void {
    this.busy.set(false);
    this.dialog().close();
  }

  /** Shows a server error on the field it points at (a taken name is a 409 on /name), else under the form. */
  fail(e: ApiError): void {
    this.busy.set(false);
    if (e.pointer === '/name') {
      this.nameError.set(e.message);
      this.document.getElementById('channel-name')?.focus();
    } else if (e.pointer === '/target') {
      this.targetError.set(e.message);
      this.document.getElementById('channel-target')?.focus();
    } else {
      this.error.set(e.message);
    }
  }

  protected setKind(value: unknown): void {
    if (KINDS.includes(value as ChannelKind)) {
      this.kind.set(value as ChannelKind);
      this.targetError.set('');
    }
  }

  protected submit(): void {
    const name = this.name().trim();
    if (!name) {
      this.nameError.set('Enter a name.');
      this.document.getElementById('channel-name')?.focus();
      return;
    }
    const checked = validateChannelTarget(this.kind(), this.target());
    if (!checked.ok) {
      this.targetError.set(checked.error);
      this.document.getElementById('channel-target')?.focus();
      return;
    }
    this.error.set('');
    this.busy.set(true);
    this.save.emit({ id: this.id(), name, kind: this.kind(), target: checked.target });
  }

  protected valueOf(event: Event): string {
    return (event.target as HTMLInputElement).value;
  }
}
