import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
} from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { provideIcons } from '@ng-icons/core';
import { lucideBellOff } from '@ng-icons/lucide';
import { DatePipe } from '@angular/common';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import type { AcknowledgeAlerts } from '../../api/generated/models/acknowledge-alerts';
import { type Alert, ALERTS_PAGE_SIZE, AlertsApi } from '../../data-access/alerts-api';
import { ALERT_RULE_LABELS } from '../../mock/query-detail';
import {
  type AlertRuleChange,
  AlertRulesApi,
  fromDraft,
  toDraft,
} from '../../data-access/alert-rules-api';
import type { ApiError } from '../../data-access/api-error';
import { AuthService } from '../../data-access/auth';
import { ChannelsApi } from '../../data-access/channels-api';
import type { AlertRuleDraft } from '../../mock/alert-rules';
import { AlertRulesCard } from './alert-rules-card';
import { QueryContext } from './query-context';
import { QueryEmptyState } from './query-empty-state';
import { choiceParam, injectUrlState, pageParam } from '../../routing/url-state';

/**
 * Alerts tab of a real Query: its Alert rules from the API, saved as you add, edit, turn on/off or remove them
 * (its author and Admins; read-only for others), and the Alerts they fired: open ones or all, newest first, with
 * the state of their message, acknowledged one by one or all at once by the Query's author and Admins.
 */
@Component({
  selector: 'app-live-query-alerts',
  imports: [
    DatePipe,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmTableImports,
    HlmToggleGroupImports,
    AlertRulesCard,
    QueryEmptyState,
  ],
  providers: [provideIcons({ lucideBellOff })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="space-y-6">
      @if (rulesFailed(); as n) {
        <p role="alert" class="text-warning text-sm">
          The Query is created, but {{ n }} Alert {{ n === '1' ? 'rule was' : 'rules were' }} not
          saved. Add {{ n === '1' ? 'it' : 'them' }} again here.
        </p>
      }
      @if (actionError(); as message) {
        <p role="alert" class="text-destructive text-sm">{{ message }}</p>
      }
      @if (rules.error()) {
        <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
          <p>The Alert rules could not be loaded.</p>
          <button hlmBtn variant="outline" size="sm" type="button" (click)="rules.reload()">
            Try again
          </button>
        </div>
      } @else if (drafts(); as list) {
        <app-alert-rules-card
          description="Each rule sends to one Channel when a complete Run makes it fire; Asset hit once Assets exist."
          [toggleable]="true"
          [readonly]="!canChange()"
          [trackedTypes]="tracked()"
          [channels]="channels()"
          [canManageChannels]="isAdmin()"
          [value]="list"
          (added)="add($event)"
          (changed)="change($event)"
          (removed)="remove($event)"
        />
      } @else {
        <p class="text-muted-foreground text-sm" aria-live="polite">Loading Alert rules…</p>
      }

      <section hlmCard aria-labelledby="fired-title">
        <div hlmCardHeader>
          <h3 hlmCardTitle id="fired-title">Alerts triggered by this Query</h3>
          <p hlmCardDescription aria-live="polite">
            Most recent first{{ page() ? ' · ' + openText() : '' }}
          </p>
          <div hlmCardAction class="flex flex-wrap items-center gap-2">
            <hlm-toggle-group
              type="single"
              variant="outline"
              size="sm"
              aria-label="Which Alerts to show"
              [value]="status()"
              (valueChange)="setStatus($event)"
            >
              <button hlmToggleGroupItem value="open">Open</button>
              <button hlmToggleGroupItem value="all">All</button>
            </hlm-toggle-group>
            @if (canChange() && (page()?.open ?? 0) > 0) {
              <button
                hlmBtn
                variant="outline"
                size="sm"
                type="button"
                [disabled]="acknowledging()"
                (click)="acknowledge({ all: true })"
              >
                Acknowledge all open
              </button>
            }
          </div>
        </div>
        <div hlmCardContent>
          @if (alertsError(); as message) {
            <p role="alert" class="text-destructive mb-3 text-sm">{{ message }}</p>
          }
          @if (alerts.error()) {
            <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
              <p>The Alerts could not be loaded.</p>
              <button hlmBtn variant="outline" size="sm" type="button" (click)="alerts.reload()">
                Try again
              </button>
            </div>
          } @else if (page(); as p) {
            @if (p.items.length) {
              <div hlmTableContainer>
                <table hlmTable>
                  <caption class="sr-only">
                    Alerts triggered by this Query
                  </caption>
                  <thead hlmTHead>
                    <tr hlmTr>
                      <th hlmTh scope="col">Fired</th>
                      <th hlmTh scope="col">Rule</th>
                      <th hlmTh scope="col">What happened</th>
                      <th hlmTh scope="col">Message</th>
                      <th hlmTh scope="col">Status</th>
                    </tr>
                  </thead>
                  <tbody hlmTBody>
                    @for (a of p.items; track a.id) {
                      <tr hlmTr>
                        <td hlmTd class="whitespace-nowrap">
                          {{ a.firedAt | date: 'MMM d, HH:mm' }}
                        </td>
                        <td hlmTd class="whitespace-nowrap">{{ ruleLabels[a.type] }}</td>
                        <td hlmTd class="max-w-96 break-words">{{ a.summary }}</td>
                        <td hlmTd class="text-sm">
                          @if (delivery(a); as d) {
                            <span
                              [class.text-destructive]="d.failed"
                              [class.text-muted-foreground]="!d.failed"
                              [attr.title]="d.reason || null"
                              >{{ d.text }}</span
                            >
                          } @else {
                            <span class="text-muted-foreground">—</span>
                          }
                        </td>
                        <td hlmTd class="whitespace-nowrap">
                          @if (a.status === 'open') {
                            <span hlmBadge variant="outline" class="text-warning border-warning/40"
                              >Open</span
                            >
                            @if (canChange()) {
                              <button
                                hlmBtn
                                variant="ghost"
                                size="sm"
                                type="button"
                                class="ms-1"
                                [disabled]="acknowledging()"
                                [attr.aria-label]="'Acknowledge: ' + a.summary"
                                (click)="acknowledge({ alertIds: [a.id] })"
                              >
                                Acknowledge
                              </button>
                            }
                          } @else {
                            <span hlmBadge variant="secondary">Acknowledged</span>
                            @if (a.acknowledgedBy) {
                              <span class="text-muted-foreground ms-1 text-xs"
                                >by {{ a.acknowledgedBy.displayName }}</span
                              >
                            }
                          }
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
              </div>
              @if (pages() > 1) {
                <nav
                  aria-label="Alert pages"
                  class="mt-3 flex items-center justify-end gap-2 text-sm"
                >
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    [disabled]="pageIndex() === 1"
                    (click)="setPage(pageIndex() - 1)"
                  >
                    Previous
                  </button>
                  <span class="text-muted-foreground">Page {{ pageIndex() }} of {{ pages() }}</span>
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    [disabled]="pageIndex() >= pages()"
                    (click)="setPage(pageIndex() + 1)"
                  >
                    Next
                  </button>
                </nav>
              }
            } @else {
              <app-query-empty-state
                icon="lucideBellOff"
                [title]="status() === 'open' ? 'No open Alerts' : 'No Alerts yet'"
              >
                Alerts show here when one of this Query's Alert rules fires after a complete Run.
              </app-query-empty-state>
            }
          } @else {
            <p class="text-muted-foreground text-sm" aria-live="polite">Loading Alerts…</p>
          }
        </div>
      </section>
    </div>
  `,
})
export class LiveQueryAlerts {
  /** From Create Query: how many Alert rules could not be saved. */
  readonly rulesFailed = input<string>();
  private readonly ctx = inject(QueryContext);
  private readonly api = inject(AlertRulesApi);
  private readonly channelsApi = inject(ChannelsApi);
  private readonly auth = inject(AuthService);

  private readonly query = computed(() =>
    this.ctx.query.hasValue() ? this.ctx.query.value() : undefined,
  );
  protected readonly tracked = computed(() => this.query()?.trackedTypes ?? []);
  protected readonly isAdmin = computed(() => this.auth.user()?.role === 'admin');
  /** Admins change any Query's rules, Analysts their own (ADR-0010). */
  protected readonly canChange = computed(() => {
    const me = this.auth.user();
    return (
      !!me && (me.role === 'admin' || (me.role === 'analyst' && this.query()?.author.id === me.id))
    );
  });
  protected readonly actionError = signal('');

  protected readonly rules = rxResource({
    params: () => this.query()?.id,
    stream: ({ params }) => this.api.list(params),
  });
  protected readonly drafts = computed(() =>
    this.rules.hasValue() ? (this.rules.value() ?? []).map(toDraft) : undefined,
  );
  protected readonly channels = computed(() =>
    this.channelsApi.list.hasValue() ? (this.channelsApi.list.value() ?? []) : [],
  );

  private readonly alertsApi = inject(AlertsApi);
  protected readonly ruleLabels = ALERT_RULE_LABELS;
  /** Which Alerts (`status=all`; default open) and the 1-based `page`, kept in the URL. */
  private readonly state = injectUrlState({
    status: choiceParam(['open', 'all'], 'open'),
    page: pageParam(),
  });
  protected readonly status = this.state.status;
  protected readonly pageIndex = this.state.page;
  protected readonly acknowledging = signal(false);
  protected readonly alertsError = signal('');
  protected readonly alerts = rxResource({
    params: () => {
      const id = this.query()?.id;
      return id ? { id, status: this.status(), page: this.pageIndex() } : undefined;
    },
    stream: ({ params }) =>
      this.alertsApi.list(params.id, {
        status: params.status === 'open' ? 'open' : undefined,
        page: params.page,
        pageSize: ALERTS_PAGE_SIZE,
      }),
  });
  protected readonly page = computed(() =>
    this.alerts.hasValue() ? this.alerts.value() : undefined,
  );
  protected readonly pages = computed(() =>
    Math.max(1, Math.ceil((this.page()?.total ?? 0) / ALERTS_PAGE_SIZE)),
  );
  protected readonly openText = computed(() => {
    const open = this.page()?.open ?? 0;
    return open === 1 ? '1 open' : `${open} open`;
  });

  protected setStatus(value: unknown): void {
    if (value === 'open' || value === 'all') {
      this.state.set({ status: value });
    }
  }

  protected setPage(page: number): void {
    this.state.set({ page });
  }

  constructor() {
    // A page past the last one (an old link, or Alerts acknowledged since) shows the last page.
    effect(() => {
      const p = this.page();
      if (p && !p.items.length && this.pageIndex() > this.pages()) {
        this.state.set({ page: this.pages() }, { replaceUrl: true });
      }
    });
  }

  /** The message's state in a word, with the reason for a retry or failure. */
  protected delivery(a: Alert): { text: string; failed: boolean; reason: string } | null {
    const d = a.delivery;
    if (!d) {
      return null;
    }
    const reason = d.error ?? '';
    switch (d.status) {
      case 'sent':
        return { text: 'Sent', failed: false, reason: '' };
      case 'failed':
        return { text: `Failed: ${reason || 'unknown reason'}`, failed: true, reason };
      default:
        return { text: reason ? 'Retrying' : 'Queued', failed: false, reason };
    }
  }

  protected async acknowledge(which: AcknowledgeAlerts): Promise<void> {
    this.acknowledging.set(true);
    this.alertsError.set('');
    try {
      await this.alertsApi.acknowledge(this.queryId(), which);
    } catch (e) {
      this.alertsError.set((e as ApiError).message);
    } finally {
      this.acknowledging.set(false);
      this.alerts.reload();
    }
  }

  protected add(draft: AlertRuleDraft): Promise<void> {
    return this.save(() => this.api.create(this.queryId(), fromDraft(draft)));
  }

  protected change(draft: AlertRuleDraft): Promise<void> {
    const { type, channelId, enabled, newHitTypes, volume, sensitivity } = fromDraft(draft);
    const change: AlertRuleChange = { type, channelId, enabled, newHitTypes, volume, sensitivity };
    return this.save(() => this.api.update(this.queryId(), draft.id, change, draft.version ?? ''));
  }

  protected remove(draft: AlertRuleDraft): Promise<void> {
    return this.save(() => this.api.remove(this.queryId(), draft.id));
  }

  private queryId(): string {
    return this.query()?.id ?? '';
  }

  /** Saves one change, then shows the rules as stored (also after a failure). */
  private async save(request: () => Promise<unknown>): Promise<void> {
    this.actionError.set('');
    try {
      await request();
    } catch (e) {
      this.actionError.set((e as ApiError).message);
    } finally {
      this.rules.reload();
    }
  }
}
