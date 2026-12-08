/**
 * Alert rules per Query (prototype store, in memory). Seeded from the mock Query detail: each rule
 * sends to one Channel (docs/PRODUCT.md, "Alert rule").
 */
import { signal } from '@angular/core';
import { type AlertChannel, type AlertRuleDraft, MOCK_CHANNELS } from './alert-rules';
import { getMockQueryDetail } from './query-detail';

const [CTI, OPS, SOC] = MOCK_CHANNELS;
const SEED_CHANNELS: Partial<Record<AlertRuleDraft['type'], AlertChannel>> = {
  'new-hit': CTI,
  'volume-change': OPS,
  'asset-hit': SOC,
};

const overrides = signal<Readonly<Record<string, readonly AlertRuleDraft[]>>>({});

function seed(queryId: string): AlertRuleDraft[] {
  return (getMockQueryDetail(queryId)?.alertRules ?? []).map((rule) => ({
    id: `${queryId}-${rule.type}`,
    type: rule.type,
    enabled: rule.enabled,
    volume: rule.volume,
    sensitivity: rule.sensitivity,
    channel: SEED_CHANNELS[rule.type] ?? SOC,
  }));
}

export function queryAlertRules(queryId: string): readonly AlertRuleDraft[] {
  return overrides()[queryId] ?? seed(queryId);
}

export function setQueryAlertRules(queryId: string, rules: readonly AlertRuleDraft[]): void {
  overrides.update((all) => ({ ...all, [queryId]: rules }));
}

/** For tests: back to the seeded state. */
export function resetMockQueryAlertRules(): void {
  overrides.set({});
}
