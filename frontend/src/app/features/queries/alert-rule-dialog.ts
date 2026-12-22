import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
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
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import { RouterLink } from '@angular/router';
import { HlmSelectImports } from '@spartan-ng/helm/select';
import {
  ALERT_RULE_OPTIONS,
  type AlertChannel,
  type AlertRuleDraft,
  channelLabel,
  describeCondition,
  SENSITIVITY_HINTS,
  SENSITIVITY_LABELS,
  VOLUME_DIRECTION_LABELS,
  volumeThresholdError,
} from '../../mock/alert-rules';
import {
  type AlertRuleType,
  type AnomalySensitivity,
  OBSERVABLE_TYPE_LABELS,
  type ObservableType,
  type VolumeDirection,
  type VolumeUnit,
} from '../../mock/query-detail';

let nextId = 0;
const keysOf = <K extends string>(record: Record<K, string>) => Object.keys(record) as K[];

/**
 * Add / edit one Alert rule: type, its condition, and one of the Organization's Channels. Opened by the parent with
 * `open()` (new) or `open(rule)` (edit); emits the rule on save. Presentational.
 */
@Component({
  selector: 'app-alert-rule-dialog',
  imports: [
    RouterLink,
    HlmButtonImports,
    HlmCheckboxImports,
    HlmSelectImports,
    HlmDialogImports,
    HlmInputImports,
    HlmLabelImports,
    HlmToggleGroupImports,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog (closed)="showErrors.set(false)">
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-lg">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>{{ editingId() ? 'Edit Alert rule' : 'Add Alert rule' }}</h3>
          <p hlmDialogDescription>Choose when this Query should alert, and where to send it.</p>
        </hlm-dialog-header>

        <form class="grid gap-5" novalidate (submit)="$event.preventDefault(); save()">
          <div class="grid gap-2">
            <span hlmLabel [id]="uid + '-type-label'">Type</span>
            <hlm-toggle-group
              type="single"
              variant="outline"
              size="sm"
              class="flex-wrap"
              [attr.aria-labelledby]="uid + '-type-label'"
              [attr.aria-describedby]="uid + '-type-hint'"
              [value]="type()"
              (valueChange)="setType($event)"
            >
              @for (o of ruleOptions; track o.type) {
                <button hlmToggleGroupItem [value]="o.type">{{ o.label }}</button>
              }
            </hlm-toggle-group>
            <p [id]="uid + '-type-hint'" class="text-muted-foreground text-xs">
              {{ typeDescription() }}
            </p>
          </div>

          @switch (type()) {
            @case ('new-hit') {
              <fieldset class="grid gap-2">
                <legend class="mb-2 text-sm font-medium">Fires on new</legend>
                <div class="flex flex-wrap gap-x-4 gap-y-2">
                  @for (t of trackedTypes(); track t) {
                    <div class="flex items-center gap-1.5">
                      <hlm-checkbox
                        [inputId]="uid + '-nh-' + t"
                        [checked]="newHitTypes().includes(t)"
                        [disabled]="newHitTypes().length === 1 && newHitTypes().includes(t)"
                        (checkedChange)="toggleNewHitType(t, $event)"
                      />
                      <label [for]="uid + '-nh-' + t" class="cursor-pointer text-sm">{{
                        typeLabels[t]
                      }}</label>
                    </div>
                  }
                </div>
                <p class="text-muted-foreground text-xs">
                  Only this Query's Tracked Observable types. You can narrow them here, not widen
                  them.
                </p>
              </fieldset>
            }
            @case ('volume-change') {
              <div class="grid gap-4 sm:grid-cols-2">
                <div class="grid gap-2">
                  <span hlmLabel [id]="uid + '-dir-label'">Direction</span>
                  <hlm-toggle-group
                    type="single"
                    variant="outline"
                    size="sm"
                    [attr.aria-labelledby]="uid + '-dir-label'"
                    [value]="direction()"
                    (valueChange)="setDirection($event)"
                  >
                    @for (d of directions; track d) {
                      <button hlmToggleGroupItem [value]="d">{{ directionLabels[d] }}</button>
                    }
                  </hlm-toggle-group>
                </div>
                <div class="grid gap-2">
                  <label hlmLabel [for]="uid + '-threshold'">By more than</label>
                  <div class="flex gap-2">
                    <input
                      hlmInput
                      type="number"
                      min="1"
                      step="1"
                      inputmode="numeric"
                      class="w-24"
                      [id]="uid + '-threshold'"
                      [attr.aria-invalid]="thresholdError() ? 'true' : null"
                      [attr.aria-describedby]="thresholdError() ? uid + '-threshold-error' : null"
                      [value]="threshold()"
                      (input)="setThreshold($event)"
                    />
                    <hlm-toggle-group
                      type="single"
                      variant="outline"
                      size="sm"
                      aria-label="Unit"
                      [value]="unit()"
                      (valueChange)="setUnit($event)"
                    >
                      <button hlmToggleGroupItem value="pct" aria-label="Percent">%</button>
                      <button hlmToggleGroupItem value="count">Results</button>
                    </hlm-toggle-group>
                  </div>
                </div>
                @if (thresholdError(); as error) {
                  <p [id]="uid + '-threshold-error'" class="text-destructive text-sm sm:col-span-2">
                    {{ error }}
                  </p>
                }
              </div>
            }
            @case ('anomaly') {
              <div class="grid gap-2">
                <span hlmLabel [id]="uid + '-sens-label'">Sensitivity</span>
                <hlm-toggle-group
                  type="single"
                  variant="outline"
                  size="sm"
                  [attr.aria-labelledby]="uid + '-sens-label'"
                  [attr.aria-describedby]="uid + '-sens-hint'"
                  [value]="sensitivity()"
                  (valueChange)="setSensitivity($event)"
                >
                  @for (s of sensitivities; track s) {
                    <button hlmToggleGroupItem [value]="s">{{ sensitivityLabels[s] }}</button>
                  }
                </hlm-toggle-group>
                <p [id]="uid + '-sens-hint'" class="text-muted-foreground text-xs">
                  {{ sensitivityHints[sensitivity()] }} Learns from the previous 14 Runs; no
                  threshold to set.
                </p>
              </div>
            }
            @case ('asset-hit') {
              <p class="text-muted-foreground text-sm">
                Fires once per Observable when a Run sees an Observable of a Tracked Observable type
                (IP, domain or URL) that matches an Asset of the Organization, including Observables
                seen before. Silenced Assets, Assets added during the Run and False positives are left
                out.
              </p>
            }
          }

          <div class="grid gap-2 border-t pt-4">
            <label hlmLabel [for]="uid + '-channel'">Channel</label>
            @if (channels().length) {
              <hlm-select
                [value]="channelId()"
                [itemToString]="channelText"
                (valueChange)="setChannel($event)"
              >
                <hlm-select-trigger
                  class="w-full"
                  [buttonId]="uid + '-channel'"
                  [attr.aria-invalid]="channelError() ? 'true' : null"
                >
                  <hlm-select-value placeholder="Choose a Channel" />
                </hlm-select-trigger>
                <hlm-select-content *hlmSelectPortal>
                  @for (c of channels(); track c.id) {
                    <hlm-select-item [value]="c.id">{{ channelText(c.id) }}</hlm-select-item>
                  }
                </hlm-select-content>
              </hlm-select>
              @if (channelError(); as error) {
                <p [id]="uid + '-channel-error'" class="text-destructive text-sm">{{ error }}</p>
              } @else if (chosenChannel(); as c) {
                <p class="text-muted-foreground text-xs">
                  Sends to <span [class.font-mono]="c.kind !== 'email'">{{ c.target }}</span>.
                </p>
              }
            } @else {
              <p class="bg-muted/60 rounded-md border px-3 py-2 text-sm" role="status">
                No Channels yet.
                @if (canManageChannels()) {
                  Add one in
                  <a
                    routerLink="/settings/channels"
                    class="underline underline-offset-4"
                    hlmDialogClose
                    >Settings → Channels</a
                  >
                  first.
                } @else {
                  An Admin adds them in Settings → Channels.
                }
              </p>
            }
          </div>

          <p class="bg-muted/60 rounded-md border px-3 py-2 text-sm" aria-live="polite">
            <span class="text-muted-foreground">Alerts when </span>{{ summary() }}.
          </p>

          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="!channels().length">
              {{ editingId() ? 'Save changes' : 'Add Alert rule' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class AlertRuleDialog {
  private readonly document = inject(DOCUMENT);
  private readonly dialog = viewChild.required(HlmDialog);

  /** The Query's Tracked Observable types: New hit can fire on these only. */
  readonly trackedTypes = input.required<readonly ObservableType[]>();
  /** The Organization's Channels to choose from. */
  readonly channels = input<readonly AlertChannel[]>([]);
  /** Admins get a link to Settings → Channels when there are none. */
  readonly canManageChannels = input(false);
  readonly saved = output<AlertRuleDraft>();

  protected readonly uid = `alert-rule-${nextId++}`;
  protected readonly ruleOptions = ALERT_RULE_OPTIONS;
  protected readonly typeLabels = OBSERVABLE_TYPE_LABELS;
  protected readonly directions = keysOf(VOLUME_DIRECTION_LABELS);
  protected readonly directionLabels = VOLUME_DIRECTION_LABELS;
  protected readonly sensitivities = keysOf(SENSITIVITY_LABELS);
  protected readonly sensitivityLabels = SENSITIVITY_LABELS;
  protected readonly sensitivityHints = SENSITIVITY_HINTS;

  protected readonly editingId = signal<string | null>(null);
  private readonly editingVersion = signal<string | undefined>(undefined);
  protected readonly type = signal<AlertRuleType>('new-hit');
  protected readonly newHitTypes = signal<readonly ObservableType[]>([]);
  protected readonly direction = signal<VolumeDirection>('increase');
  protected readonly unit = signal<VolumeUnit>('pct');
  protected readonly threshold = signal(50);
  protected readonly sensitivity = signal<AnomalySensitivity>('medium');
  protected readonly channelId = signal('');
  protected readonly showErrors = signal(false);

  protected readonly typeDescription = computed(
    () => ALERT_RULE_OPTIONS.find((o) => o.type === this.type())?.description ?? '',
  );
  private readonly volume = computed(() => ({
    direction: this.direction(),
    unit: this.unit(),
    threshold: this.threshold(),
  }));
  protected readonly thresholdError = computed(() =>
    this.type() === 'volume-change' && this.showErrors()
      ? volumeThresholdError(this.volume())
      : null,
  );
  protected readonly chosenChannel = computed(() =>
    this.channels().find((c) => c.id === this.channelId()),
  );
  protected readonly channelError = computed(() =>
    this.showErrors() && !this.chosenChannel() ? 'Choose a Channel.' : null,
  );
  protected readonly channelText = (id: unknown): string => {
    const c = this.channels().find((x) => x.id === id);
    return c ? channelLabel(c) : '';
  };
  protected readonly summary = computed(() => {
    const condition = describeCondition({
      type: this.type(),
      newHitTypes: this.newHitTypes(),
      volume: this.volume(),
      sensitivity: this.sensitivity(),
    });
    const c = this.chosenChannel();
    const first = condition.charAt(0).toLowerCase() + condition.slice(1);
    return c ? `${first}, to ${channelLabel(c)}` : first;
  });

  /** Opens the dialog empty (new rule) or filled with `rule` (edit). */
  open(rule?: AlertRuleDraft): void {
    this.editingId.set(rule?.id ?? null);
    this.editingVersion.set(rule?.version);
    this.type.set(rule?.type ?? 'new-hit');
    this.newHitTypes.set(
      rule?.newHitTypes?.filter((t) => this.trackedTypes().includes(t)) ?? [...this.trackedTypes()],
    );
    if (!this.newHitTypes().length) this.newHitTypes.set([...this.trackedTypes()]);
    this.direction.set(rule?.volume?.direction ?? 'increase');
    this.unit.set(rule?.volume?.unit ?? 'pct');
    this.threshold.set(rule?.volume?.threshold ?? 50);
    this.sensitivity.set(rule?.sensitivity ?? 'medium');
    this.channelId.set(
      rule?.channel.id ?? (this.channels().length === 1 ? this.channels()[0].id : ''),
    );
    this.showErrors.set(false);
    this.dialog().open();
  }

  protected valueOf(event: Event): string {
    return event.target instanceof HTMLInputElement ? event.target.value : '';
  }

  protected setType(value: unknown): void {
    const option = ALERT_RULE_OPTIONS.find((o) => o.type === value);
    if (option) this.type.set(option.type);
  }

  protected setDirection(value: unknown): void {
    const d = this.directions.find((x) => x === value);
    if (d) this.direction.set(d);
  }

  protected setUnit(value: unknown): void {
    if (value === 'pct' || value === 'count') this.unit.set(value);
  }

  protected setThreshold(event: Event): void {
    const raw = this.valueOf(event);
    this.threshold.set(raw === '' ? 0 : Number(raw));
  }

  protected setSensitivity(value: unknown): void {
    const s = this.sensitivities.find((x) => x === value);
    if (s) this.sensitivity.set(s);
  }

  protected setChannel(value: unknown): void {
    this.channelId.set(typeof value === 'string' ? value : '');
  }

  protected toggleNewHitType(type: ObservableType, checked: boolean): void {
    this.newHitTypes.update((types) => {
      const next = checked ? [...types, type] : types.filter((t) => t !== type);
      return next.length ? this.trackedTypes().filter((t) => next.includes(t)) : types;
    });
  }

  protected save(): void {
    this.showErrors.set(true);
    const channel = this.chosenChannel();
    const type = this.type();
    if (type === 'volume-change' && volumeThresholdError(this.volume())) {
      this.document.getElementById(`${this.uid}-threshold`)?.focus();
      return;
    }
    if (!channel) {
      this.document.getElementById(`${this.uid}-channel`)?.focus();
      return;
    }
    this.saved.emit({
      id: this.editingId() ?? `rule-${Date.now()}-${nextId++}`,
      type,
      newHitTypes: type === 'new-hit' ? this.newHitTypes() : undefined,
      volume: type === 'volume-change' ? this.volume() : undefined,
      sensitivity: type === 'anomaly' ? this.sensitivity() : undefined,
      channel,
      version: this.editingVersion(),
    });
    this.dialog().close();
  }
}
