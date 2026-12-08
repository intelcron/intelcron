import { LiveViewTab } from './live-view-tab';
import { UnifiedViewContext } from './unified-view-context';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, inject } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideInfo } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmSwitchImports } from '@spartan-ng/helm/switch';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { ALERT_RULE_LABELS, type AlertRuleType } from '../../mock/query-detail';
import { getMockUnifiedViewDetail } from '../../mock/unified-view';

const RULE_DESCRIPTIONS: Partial<Record<AlertRuleType, string>> = {
  'new-hit': 'An Observable is seen for the first time across all member Queries.',
  'asset-hit':
    'An Observable matches one of your Assets. Fires once per Observable, whichever Connectors found it.',
};

/**
 * Unified view Alerts tab: the view's own New hit and Asset hit rules (no Volume change or Anomaly: a view has
 * no Runs) and the Alerts this view triggered.
 */
@Component({
  selector: 'app-unified-view-alerts',
  imports: [
    LiveViewTab,
    DatePipe,
    NgIcon,
    HlmBadgeImports,
    HlmCardImports,
    HlmSwitchImports,
    HlmTableImports,
  ],
  providers: [provideIcons({ lucideInfo })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (!ctx.isMock()) {
      <app-live-view-tab tab="alerts" />
    } @else {
      @if (detail(); as d) {
        <div class="space-y-6">
          <p
            class="bg-muted text-muted-foreground flex items-start gap-2 rounded-md px-4 py-3 text-sm"
          >
            <ng-icon name="lucideInfo" class="mt-0.5 shrink-0" aria-hidden="true" />
            <span>
              These rules apply to the combined Observables of this Unified view. Volume change and
              Anomaly are only available on a Query, because a Unified view has no Runs of its own.
            </span>
          </p>

          <section aria-label="Alert rules" class="grid gap-4 md:grid-cols-2">
            @for (rule of d.alertRules; track rule.type) {
              <div hlmCard>
                <div hlmCardHeader>
                  <h3 hlmCardTitle [id]="'view-rule-' + rule.type">{{ ruleLabels[rule.type] }}</h3>
                  <p hlmCardDescription>{{ descriptions[rule.type] }}</p>
                  <div hlmCardAction>
                    <hlm-switch
                      [checked]="rule.enabled"
                      [attr.aria-labelledby]="'view-rule-' + rule.type"
                    />
                  </div>
                </div>
                <div hlmCardContent class="space-y-3 text-sm">
                  @if (rule.assets) {
                    <div class="space-y-1.5">
                      <p class="text-muted-foreground">Assets</p>
                      <ul class="flex flex-wrap gap-1.5">
                        @for (asset of rule.assets; track asset) {
                          <li>
                            <span hlmBadge variant="outline" class="font-mono">{{ asset }}</span>
                          </li>
                        }
                      </ul>
                    </div>
                  }
                  <div class="space-y-1.5">
                    <p class="text-muted-foreground">Channels</p>
                    <ul class="flex flex-wrap gap-1.5">
                      @for (channel of rule.channels; track channel) {
                        <li>
                          <span hlmBadge variant="secondary">{{ channel }}</span>
                        </li>
                      }
                    </ul>
                  </div>
                </div>
              </div>
            }
          </section>

          <section hlmCard aria-labelledby="view-fired-title">
            <div hlmCardHeader>
              <h3 hlmCardTitle id="view-fired-title">Alerts triggered by this Unified view</h3>
              <p hlmCardDescription>Most recent first</p>
            </div>
            <div hlmCardContent>
              <div hlmTableContainer>
                <table hlmTable>
                  <caption class="sr-only">
                    Alerts triggered by this Unified view
                  </caption>
                  <thead hlmTHead>
                    <tr hlmTr>
                      <th hlmTh scope="col">Fired</th>
                      <th hlmTh scope="col">Rule</th>
                      <th hlmTh scope="col">Details</th>
                      <th hlmTh scope="col">Status</th>
                    </tr>
                  </thead>
                  <tbody hlmTBody>
                    @for (alert of alerts(); track alert.id) {
                      <tr hlmTr>
                        <td hlmTd class="whitespace-nowrap">
                          {{ alert.firedAt | date: 'MMM d, HH:mm' }}
                        </td>
                        <td hlmTd class="whitespace-nowrap">{{ ruleLabels[alert.type] }}</td>
                        <td hlmTd>{{ alert.summary }}</td>
                        <td hlmTd>
                          @if (alert.status === 'open') {
                            <span hlmBadge variant="outline" class="text-warning border-warning/40"
                              >Open</span
                            >
                          } @else {
                            <span hlmBadge variant="secondary">Acknowledged</span>
                          }
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
              </div>
            </div>
          </section>
        </div>
      }
    }
  `,
})
export class UnifiedViewAlerts {
  protected readonly ctx = inject(UnifiedViewContext);
  readonly viewId = input('');
  protected readonly detail = computed(() => getMockUnifiedViewDetail(this.viewId()));
  protected readonly alerts = computed(() =>
    [...(this.detail()?.alerts ?? [])].sort((a, b) => b.firedAt.getTime() - a.firedAt.getTime()),
  );
  protected readonly ruleLabels = ALERT_RULE_LABELS;
  protected readonly descriptions = RULE_DESCRIPTIONS;
}
