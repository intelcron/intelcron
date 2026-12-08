import { LiveQueryAlerts } from './live-query-alerts';
import { QueryContext } from './query-context';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, inject } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideInfo } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { type AlertRuleDraft, MOCK_CHANNELS } from '../../mock/alert-rules';
import { ALERT_RULE_LABELS, getMockQueryDetail } from '../../mock/query-detail';
import { queryAlertRules, setQueryAlertRules } from '../../mock/query-alert-rules';
import { trackedTypes } from '../../mock/tracked-types';
import { AlertRulesCard } from './alert-rules-card';

/**
 * Alerts tab: this Query's own Alert rules and the Alerts it triggered. Unified views have their own
 * rules (docs/PRODUCT.md), shown on the view.
 */
@Component({
  selector: 'app-query-alerts',
  imports: [
    LiveQueryAlerts,
    DatePipe,
    NgIcon,
    HlmCardImports,
    HlmBadgeImports,
    HlmTableImports,
    AlertRulesCard,
  ],
  providers: [provideIcons({ lucideInfo })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (detail(); as d) {
      <div class="space-y-6">
        @if (d.views.length) {
          <p
            class="bg-muted text-muted-foreground flex items-start gap-2 rounded-md px-4 py-3 text-sm"
          >
            <ng-icon name="lucideInfo" class="mt-0.5 shrink-0" aria-hidden="true" />
            <span>
              These rules apply to this Query only. Unified views it is part of (<strong
                class="text-foreground"
                >{{ viewNames() }}</strong
              >) have their own Alert rules.
            </span>
          </p>
        }

        <app-alert-rules-card
          description="Each rule sends to one Channel. False positives never trigger New hit or Asset hit. Changes apply from the next Run; Alerts already sent stay as they were."
          [toggleable]="true"
          [trackedTypes]="tracked()"
          [channels]="mockChannels"
          [value]="rules()"
          (valueChange)="setRules($event)"
        />

        <section hlmCard aria-labelledby="fired-title">
          <div hlmCardHeader>
            <h3 hlmCardTitle id="fired-title">Alerts triggered by this Query</h3>
            <p hlmCardDescription>Most recent first</p>
          </div>
          <div hlmCardContent>
            <div hlmTableContainer>
              <table hlmTable>
                <caption class="sr-only">
                  Alerts triggered by this Query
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
                  @for (alert of d.alerts; track alert.id) {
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
    } @else if (!ctx.isMock()) {
      <app-live-query-alerts [rulesFailed]="rulesFailed()" />
    }
  `,
})
export class QueryAlerts {
  readonly queryId = input('');
  /** Set by Create Query when some Alert rules could not be saved. */
  readonly rulesFailed = input<string>();
  protected readonly ctx = inject(QueryContext);
  protected readonly detail = computed(() => getMockQueryDetail(this.queryId()));
  protected readonly viewNames = computed(
    () =>
      this.detail()
        ?.views.map((v) => v.name)
        .join(', ') ?? '',
  );
  protected readonly ruleLabels = ALERT_RULE_LABELS;
  protected readonly rules = computed(() => queryAlertRules(this.queryId()));
  protected readonly mockChannels = MOCK_CHANNELS;
  protected readonly tracked = computed(() => {
    const q = this.detail()?.query;
    return q ? trackedTypes(q) : [];
  });

  protected setRules(rules: readonly AlertRuleDraft[]): void {
    setQueryAlertRules(this.queryId(), rules);
  }
}
