import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideActivity,
  lucideCircleAlert,
  lucideClock,
  lucideExternalLink,
  lucideKeyRound,
  lucideLock,
  lucideSearchCode,
} from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmSwitchImports } from '@spartan-ng/helm/switch';
import type { Connector, KeyCheck } from '../../data-access/connectors-api';
import type { MockConnectorInfo } from '../../mock/connectors';
import type { QuotaUnit } from '../../mock/test-search';
import { timeAgo } from '../queries/format';

export interface ConnectorCardModel {
  /** Catalog facts from the API; the monogram is still mock data. */
  info: MockConnectorInfo;
  organizationKey: Connector['organizationKey'];
  personalKey: Connector['personalKey'];
  /** Whether "Check key" is available (the platform supports it and the user may search). */
  canCheck: boolean;
  /** The last key check on this page: its result, an error message, or busy. */
  check?: { busy: boolean; result?: KeyCheck; error?: string };
  unit: QuotaUnit;
  resetText: string;
  enabled: boolean;
  /** The Organization's Queries on this Connector (deleted ones not counted), and how many are Active. */
  queries: number;
  activeQueries: number;
  /** When the platform was last called for a Run or a Test search; undefined when never. */
  lastUsed: Date | undefined;
}

/** Usage share from which the quota bar turns into a warning. */
const WARNING_PCT = 80;

/**
 * One Connector: monogram + name + description, enabled switch (Admins), quota usage this period, last
 * used, Queries, the Organization key (from an environment variable, read-only, or stored) and your own key,
 * and links to the website and status page. Keys show only their last 4 characters. Presentational.
 */
@Component({
  selector: 'app-connector-card',
  imports: [
    RouterLink,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmSwitchImports,
  ],
  providers: [
    provideIcons({
      lucideActivity,
      lucideCircleAlert,
      lucideClock,
      lucideExternalLink,
      lucideKeyRound,
      lucideLock,
      lucideSearchCode,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block' },
  template: `
    @let c = model();
    <section
      hlmCard
      class="h-full"
      [class.opacity-75]="!c.enabled"
      [attr.aria-labelledby]="'connector-' + c.info.id"
    >
      <div hlmCardHeader>
        <div class="flex items-start gap-3">
          <div
            class="bg-muted text-foreground flex size-11 shrink-0 items-center justify-center rounded-lg border text-base font-semibold tracking-tight"
            aria-hidden="true"
          >
            {{ c.info.monogram }}
          </div>
          <div class="min-w-0 space-y-1">
            <h3 hlmCardTitle [id]="'connector-' + c.info.id">{{ c.info.name }}</h3>
            <p hlmCardDescription>{{ c.info.description }}</p>
          </div>
        </div>
        <div hlmCardAction class="flex items-center gap-2">
          <span
            class="text-sm"
            [class.text-muted-foreground]="!c.enabled"
            [id]="'connector-state-' + c.info.id"
          >
            {{ c.enabled ? 'Enabled' : 'Disabled' }}
          </span>
          <hlm-switch
            [checked]="switchOn()"
            [disabled]="!canManage()"
            [aria-label]="'Enable ' + c.info.name"
            (checkedChange)="enabledChange.emit($event)"
          />
        </div>
      </div>

      <div hlmCardContent class="space-y-5">
        <div class="space-y-2">
          <div class="flex items-baseline justify-between gap-3 text-sm">
            <span class="font-medium">Quota this {{ c.unit.period }}</span>
            @if (unlimited()) {
              <span class="text-lg leading-none" aria-hidden="true">∞</span>
            } @else if (usage()) {
              <span class="text-muted-foreground tabular-nums">{{ pct() }}%</span>
            }
          </div>
          @if (unlimited()) {
            <p class="text-muted-foreground text-xs">
              Unlimited {{ c.unit.plural }} on this key
              <span> · from {{ c.info.name }}, just now</span>
            </p>
          } @else if (usage()) {
            <div
              class="bg-muted h-2 overflow-hidden rounded-full"
              role="progressbar"
              [attr.aria-label]="c.info.name + ' quota used this ' + c.unit.period"
              [attr.aria-valuenow]="pct()"
              aria-valuemin="0"
              aria-valuemax="100"
              [attr.aria-valuetext]="usageText()"
            >
              <div
                class="h-full rounded-full"
                [class]="warning() ? 'bg-warning' : 'bg-primary'"
                [style.width.%]="pct()"
              ></div>
            </div>
            <p class="text-muted-foreground flex flex-wrap justify-between gap-x-3 text-xs">
              <span class="tabular-nums" [class.text-warning]="warning()"
                >{{ usageText() }}
                <span class="text-muted-foreground"> · from {{ c.info.name }}, just now</span>
              </span>
              <span>{{ c.resetText }}</span>
            </p>
          } @else if (c.check?.busy) {
            <p class="text-muted-foreground text-xs" role="status">
              Asking {{ c.info.name }} for its usage…
            </p>
          } @else {
            <p class="text-muted-foreground text-xs">Not available yet</p>
          }
        </div>

        <dl class="grid gap-3 text-sm sm:grid-cols-2">
          <div class="space-y-1">
            <dt class="text-muted-foreground flex items-center gap-1.5 text-xs">
              <ng-icon name="lucideClock" aria-hidden="true" />Last used
            </dt>
            <dd class="font-medium">{{ c.lastUsed ? timeAgo(c.lastUsed) : 'Never' }}</dd>
          </div>
          <div class="space-y-1">
            <dt class="text-muted-foreground flex items-center gap-1.5 text-xs">
              <ng-icon name="lucideSearchCode" aria-hidden="true" />Queries
            </dt>
            <dd>
              <a
                [routerLink]="'/queries'"
                [queryParams]="{ connector: c.info.id }"
                class="font-medium underline-offset-4 hover:underline"
              >
                {{ c.queries }} · {{ c.activeQueries }} active
              </a>
            </dd>
          </div>
        </dl>

        <section
          class="space-y-3 rounded-md border p-3"
          [attr.aria-labelledby]="'connector-keys-' + c.info.id"
        >
          <h4
            class="flex items-center gap-1.5 text-sm font-medium"
            [id]="'connector-keys-' + c.info.id"
          >
            <ng-icon name="lucideKeyRound" aria-hidden="true" />API keys
          </h4>
          <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
            <div class="min-w-0 space-y-0.5">
              <p class="text-muted-foreground text-xs">Organization key</p>
              @switch (c.organizationKey.source) {
                @case ('env') {
                  <p class="flex items-center gap-1.5">
                    <ng-icon name="lucideLock" aria-hidden="true" class="text-muted-foreground" />
                    <span
                      >Set via
                      <code class="bg-muted rounded px-1 text-xs">{{
                        c.organizationKey.envVars.join(' + ')
                      }}</code>
                      · ••••{{ c.organizationKey.last4 }}</span
                    >
                  </p>
                }
                @case ('stored') {
                  <p>Set · ••••{{ c.organizationKey.last4 }}</p>
                }
                @default {
                  <p class="text-warning flex items-center gap-1.5">
                    <ng-icon name="lucideCircleAlert" aria-hidden="true" />No API key
                  </p>
                }
              }
            </div>
            @if (canManage() && c.organizationKey.source !== 'env') {
              <div class="flex gap-2">
                @if (c.organizationKey.source === 'stored') {
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    [disabled]="!keyStorage()"
                    (click)="setOrgKey.emit()"
                  >
                    Replace
                  </button>
                  <button
                    hlmBtn
                    variant="ghost"
                    size="sm"
                    type="button"
                    (click)="removeOrgKey.emit()"
                  >
                    Remove
                  </button>
                } @else {
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    [disabled]="!keyStorage()"
                    (click)="setOrgKey.emit()"
                  >
                    Set key
                  </button>
                }
              </div>
            }
          </div>
          @if (canManage() && c.organizationKey.source === 'none' && !keyStorage()) {
            <p class="text-muted-foreground text-xs">
              Set <code>{{ c.organizationKey.envVars.join(' + ') }}</code> on the server, or set
              <code>INTELCRON_SECRET_KEY</code> to enter keys here.
            </p>
          }
          @if (canSetPersonal()) {
            <div class="flex flex-wrap items-center justify-between gap-2 border-t pt-3 text-sm">
              <div class="min-w-0 space-y-0.5">
                <p class="text-muted-foreground text-xs">Your key</p>
                @if (c.personalKey.set) {
                  <p>
                    Set · ••••{{ c.personalKey.last4 }}
                    <span class="text-muted-foreground">(used for your searches)</span>
                  </p>
                } @else {
                  <p class="text-muted-foreground">
                    Not set: your searches use the Organization key
                  </p>
                }
              </div>
              <div class="flex gap-2">
                @if (c.personalKey.set) {
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    [disabled]="!keyStorage()"
                    (click)="setMyKey.emit()"
                  >
                    Replace
                  </button>
                  <button
                    hlmBtn
                    variant="ghost"
                    size="sm"
                    type="button"
                    (click)="removeMyKey.emit()"
                  >
                    Remove
                  </button>
                } @else {
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    [disabled]="!keyStorage()"
                    (click)="setMyKey.emit()"
                  >
                    Set your key
                  </button>
                }
              </div>
            </div>
          }
        </section>

        @if (c.canCheck) {
          <div class="flex flex-wrap items-center gap-3 text-sm">
            <button
              hlmBtn
              variant="outline"
              size="sm"
              type="button"
              [disabled]="c.check?.busy"
              (click)="checkKey.emit()"
            >
              {{ c.check?.busy ? 'Checking…' : 'Check key' }}
            </button>
            <p role="status" aria-live="polite" class="min-w-0">
              @if (c.check?.result; as r) {
                @if (r.valid) {
                  <span class="text-success">Key works</span>
                  <span class="text-muted-foreground">
                    ({{ keyUsedLabels[r.keyUsed] }}){{ r.plan ? ' · plan ' + r.plan : '' }}</span
                  >
                } @else {
                  <span class="text-destructive">{{
                    r.detail ?? 'The platform rejected this key.'
                  }}</span>
                }
              } @else if (c.check?.error) {
                <span class="text-destructive">{{ c.check?.error }}</span>
              }
            </p>
          </div>
        }

        @if (!c.enabled) {
          <p class="bg-muted text-muted-foreground rounded-md px-3 py-2 text-sm">
            Disabled: its Queries and Test searches do not run and use no quota.
          </p>
        }
      </div>

      <div hlmCardFooter class="flex flex-wrap gap-x-5 gap-y-2 text-sm">
        @if (c.info.statusUrl) {
          <a
            [href]="c.info.statusUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="inline-flex items-center gap-1.5 underline-offset-4 hover:underline"
          >
            <ng-icon name="lucideActivity" aria-hidden="true" />Status page<span class="sr-only">
              of {{ c.info.name }} (opens in a new tab)</span
            >
          </a>
        } @else {
          <span class="text-muted-foreground inline-flex items-center gap-1.5">
            <ng-icon name="lucideActivity" aria-hidden="true" />No public status page
          </span>
        }
        <a
          [href]="c.info.website"
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex items-center gap-1.5 underline-offset-4 hover:underline"
        >
          <ng-icon name="lucideExternalLink" aria-hidden="true" />Website<span class="sr-only">
            of {{ c.info.name }} (opens in a new tab)</span
          >
        </a>
      </div>
    </section>
  `,
})
export class ConnectorCard {
  readonly model = input.required<ConnectorCardModel>();
  /** Whether the switch shows "on" (false while a disable is awaiting confirmation). */
  readonly switchOn = input.required<boolean>();
  /** Admins: enable/disable and the Organization key. */
  readonly canManage = input(false);
  /** Analysts and Admins: their own key. */
  readonly canSetPersonal = input(false);
  /** Keys can be entered here (INTELCRON_SECRET_KEY is set on the server). */
  readonly keyStorage = input(false);
  readonly enabledChange = output<boolean>();
  readonly setOrgKey = output<void>();
  readonly removeOrgKey = output<void>();
  readonly setMyKey = output<void>();
  readonly removeMyKey = output<void>();
  readonly checkKey = output<void>();

  protected readonly keyUsedLabels: Record<KeyCheck['keyUsed'], string> = {
    personal: 'your key',
    env: 'Organization key',
    stored: 'Organization key',
  };

  /** Usage as the platform reported it in the last key check; undefined when there is none. */
  protected readonly usage = computed(() => this.model().check?.result?.quota);
  /** The key has no limit (Shodan's corporate plans): ∞ instead of a quota bar. */
  protected readonly unlimited = computed(() => this.model().check?.result?.unlimited === true);

  protected readonly pct = computed(() => {
    const usage = this.usage();
    return usage && usage.limit > 0
      ? Math.min(100, Math.round((usage.used / usage.limit) * 100))
      : 0;
  });
  protected readonly warning = computed(() => this.pct() >= WARNING_PCT);
  protected readonly usageText = computed(() => {
    const usage = this.usage();
    return usage
      ? `${usage.used.toLocaleString()} of ${usage.limit.toLocaleString()} ${this.model().unit.plural}`
      : '';
  });
  protected readonly timeAgo = (date: Date) => timeAgo(date, new Date());
}
