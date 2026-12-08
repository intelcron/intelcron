import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { createAlertRule } from '../api/generated/fn/alerting/create-alert-rule';
import { deleteAlertRule } from '../api/generated/fn/alerting/delete-alert-rule';
import { listAlertRules } from '../api/generated/fn/alerting/list-alert-rules';
import { updateAlertRule } from '../api/generated/fn/alerting/update-alert-rule';
import type { AlertRule } from '../api/generated/models/alert-rule';
import type { AlertRuleChange } from '../api/generated/models/alert-rule-change';
import type { NewAlertRule } from '../api/generated/models/new-alert-rule';
import type { AlertRuleDraft } from '../mock/alert-rules';
import { toApiError } from './api-error';

export type { AlertRule, AlertRuleChange, NewAlertRule };

/** A saved rule as the Alert rules card shows it. */
export function toDraft(rule: AlertRule): AlertRuleDraft {
  return {
    id: rule.id,
    type: rule.type,
    enabled: rule.enabled,
    newHitTypes: rule.type === 'new-hit' ? rule.newHitTypes : undefined,
    volume: rule.volume,
    sensitivity: rule.sensitivity,
    channel: {
      id: rule.channel.id,
      name: rule.channel.name,
      kind: rule.channel.kind,
      target: rule.channel.target,
    },
    version: rule.version,
    learning: rule.learning ?? undefined,
  };
}

/** The API body for a rule from the card (only the fields of its type). */
export function fromDraft(draft: AlertRuleDraft): NewAlertRule {
  return {
    type: draft.type,
    channelId: draft.channel.id,
    enabled: draft.enabled !== false,
    ...(draft.type === 'new-hit' ? { newHitTypes: [...(draft.newHitTypes ?? [])] } : {}),
    ...(draft.type === 'volume-change' && draft.volume ? { volume: { ...draft.volume } } : {}),
    ...(draft.type === 'anomaly' && draft.sensitivity ? { sensitivity: draft.sensitivity } : {}),
  };
}

/** Data access for a Query's Alert rules (alerting, ADR-0009); changes reject with ApiError. */
@Injectable({ providedIn: 'root' })
export class AlertRulesApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  list(queryId: string): Observable<AlertRule[]> {
    return listAlertRules(this.http, this.config.rootUrl, { queryId }).pipe(
      map((r) => r.body.items),
    );
  }

  create(queryId: string, rule: NewAlertRule): Promise<AlertRule> {
    return this.call(createAlertRule(this.http, this.config.rootUrl, { queryId, body: rule }));
  }

  /** PATCH based on the version the rule was read at (412 when someone changed it meanwhile). */
  update(
    queryId: string,
    ruleId: string,
    change: AlertRuleChange,
    version: string,
  ): Promise<AlertRule> {
    return this.call(
      updateAlertRule(this.http, this.config.rootUrl, {
        queryId,
        ruleId,
        'If-Match': `"${version}"`,
        body: change,
      }),
    );
  }

  async remove(queryId: string, ruleId: string): Promise<void> {
    await this.call(deleteAlertRule(this.http, this.config.rootUrl, { queryId, ruleId }));
  }

  private call<T>(request: Observable<{ body: T }>): Promise<T> {
    return firstValueFrom(
      request.pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
  }
}
