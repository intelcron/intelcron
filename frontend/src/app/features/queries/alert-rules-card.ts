import { ChangeDetectionStrategy, Component, input, model, output, viewChild } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideBellOff, lucideBellPlus, lucidePencil, lucideTrash2 } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmSwitchImports } from '@spartan-ng/helm/switch';
import {
  ALERT_RULE_OPTIONS,
  type AlertChannel,
  type AlertRuleDraft,
  channelLabel,
  describeCondition,
} from '../../mock/alert-rules';
import type { AlertRuleType, ObservableType } from '../../mock/query-detail';
import { AlertRuleDialog } from './alert-rule-dialog';

const RULE_LABELS = Object.fromEntries(ALERT_RULE_OPTIONS.map((o) => [o.type, o.label])) as Record<
  AlertRuleType,
  string
>;

/**
 * Alert rules of a Query (Create Query and the Alerts tab): "Add Alert rule" opens a dialog. Each rule
 * shows its condition and Channel with Edit / Remove, and optionally an on/off switch.
 * Presentational: two-way `value`.
 */
@Component({
  selector: 'app-alert-rules-card',
  host: { class: 'block' },
  imports: [
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmSwitchImports,
    AlertRuleDialog,
  ],
  providers: [provideIcons({ lucideBellOff, lucideBellPlus, lucidePencil, lucideTrash2 })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section hlmCard aria-labelledby="alert-rules-title">
      <div hlmCardHeader>
        <h2 hlmCardTitle id="alert-rules-title">Alert rules</h2>
        <p hlmCardDescription>{{ description() }}</p>
        @if (value().length && !readonly()) {
          <div hlmCardAction>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="dialog().open()">
              <ng-icon name="lucideBellPlus" aria-hidden="true" />Add Alert rule
            </button>
          </div>
        }
      </div>
      <div hlmCardContent>
        @if (value().length) {
          <ul class="divide-y rounded-md border">
            @for (rule of value(); track rule.id) {
              <li class="flex flex-wrap items-start gap-x-4 gap-y-2 px-4 py-3">
                @if (toggleable()) {
                  <hlm-switch
                    class="mt-0.5"
                    [disabled]="readonly()"
                    [checked]="rule.enabled !== false"
                    [aria-label]="labels[rule.type] + ' rule to ' + channel(rule) + ' on'"
                    (checkedChange)="setEnabled(rule.id, $event)"
                  />
                }
                <div class="min-w-0 flex-1 space-y-1" [class.opacity-60]="rule.enabled === false">
                  <p class="flex flex-wrap items-center gap-2 text-sm font-medium">
                    {{ labels[rule.type] }}
                    <span hlmBadge variant="secondary" class="font-normal">{{
                      channel(rule)
                    }}</span>
                    @if (rule.enabled === false) {
                      <span hlmBadge variant="outline" class="font-normal">Off</span>
                    }
                  </p>
                  <p class="text-muted-foreground text-sm">{{ condition(rule) }}</p>
                  @if (rule.learning; as l) {
                    <p class="text-muted-foreground text-xs">
                      Learning: {{ l.runs }} of {{ l.needed }} complete Runs before it can fire.
                    </p>
                  }
                </div>
                @if (!readonly()) {
                  <div class="flex gap-1">
                    <button
                      hlmBtn
                      variant="ghost"
                      size="icon-sm"
                      type="button"
                      [attr.aria-label]="'Edit ' + labels[rule.type] + ' rule to ' + channel(rule)"
                      (click)="dialog().open(rule)"
                    >
                      <ng-icon name="lucidePencil" aria-hidden="true" />
                    </button>
                    <button
                      hlmBtn
                      variant="ghost"
                      size="icon-sm"
                      type="button"
                      [attr.aria-label]="
                        'Remove ' + labels[rule.type] + ' rule to ' + channel(rule)
                      "
                      (click)="remove(rule.id)"
                    >
                      <ng-icon name="lucideTrash2" aria-hidden="true" />
                    </button>
                  </div>
                }
              </li>
            }
          </ul>
        } @else {
          <div
            class="flex flex-col items-center gap-3 rounded-md border border-dashed px-4 py-8 text-center"
          >
            <ng-icon
              name="lucideBellOff"
              size="24"
              class="text-muted-foreground"
              aria-hidden="true"
            />
            <div class="space-y-1">
              <p class="text-sm font-medium">No Alert rules yet</p>
              <p class="text-muted-foreground text-sm">
                Runs still store Results and Observables; nobody is notified.
              </p>
            </div>
            @if (!readonly()) {
              <button hlmBtn variant="outline" size="sm" type="button" (click)="dialog().open()">
                <ng-icon name="lucideBellPlus" aria-hidden="true" />Add Alert rule
              </button>
            }
          </div>
        }
      </div>
    </section>
    <app-alert-rule-dialog
      [trackedTypes]="trackedTypes()"
      [channels]="channels()"
      [canManageChannels]="canManageChannels()"
      (saved)="upsert($event)"
    />
  `,
})
export class AlertRulesCard {
  readonly value = model.required<readonly AlertRuleDraft[]>();
  readonly trackedTypes = input.required<readonly ObservableType[]>();
  readonly description = input(
    'Optional. Get notified when this Query finds something. You can add rules later too.',
  );
  /** Show an on/off switch per rule (existing Queries). */
  readonly toggleable = input(false);
  /** The Organization's Channels for the rule dialog. */
  readonly channels = input<readonly AlertChannel[]>([]);
  readonly canManageChannels = input(false);
  /** Only show the rules (Viewers, and Analysts on someone else's Query). */
  readonly readonly = input(false);
  /** Each change, for a parent that saves it right away (the live Alerts tab). */
  readonly added = output<AlertRuleDraft>();
  readonly changed = output<AlertRuleDraft>();
  readonly removed = output<AlertRuleDraft>();

  protected readonly dialog = viewChild.required(AlertRuleDialog);
  protected readonly labels = RULE_LABELS;

  /** New hit fires on its own types within the current tracked types (all tracked if none are left). */
  protected condition(rule: AlertRuleDraft): string {
    if (rule.type !== 'new-hit') return describeCondition(rule);
    const tracked = this.trackedTypes();
    const kept = (rule.newHitTypes ?? []).filter((t) => tracked.includes(t));
    return describeCondition({ ...rule, newHitTypes: kept.length ? kept : tracked });
  }

  protected channel(rule: AlertRuleDraft): string {
    return channelLabel(rule.channel);
  }

  protected upsert(rule: AlertRuleDraft): void {
    const existing = this.value().find((r) => r.id === rule.id);
    const saved = existing ? { ...rule, enabled: existing.enabled } : rule;
    this.value.update((rules) =>
      existing ? rules.map((r) => (r.id === rule.id ? saved : r)) : [...rules, saved],
    );
    (existing ? this.changed : this.added).emit(saved);
  }

  protected setEnabled(id: string, enabled: boolean): void {
    const rule = this.value().find((r) => r.id === id);
    this.value.update((rules) => rules.map((r) => (r.id === id ? { ...r, enabled } : r)));
    if (rule) {
      this.changed.emit({ ...rule, enabled });
    }
  }

  protected remove(id: string): void {
    const rule = this.value().find((r) => r.id === id);
    this.value.update((rules) => rules.filter((r) => r.id !== id));
    if (rule) {
      this.removed.emit(rule);
    }
  }
}
