/**
 * Alert rule drafts for Create Query: types, conditions, Channels (docs/PRODUCT.md, "Alert rule" and
 * "Channel"), plus plain-language descriptions and validation. Prototype only: nothing is saved.
 */
import {
  type AlertRuleType,
  type AnomalySensitivity,
  OBSERVABLE_TYPE_LABELS,
  type ObservableType,
  type VolumeCondition,
  type VolumeDirection,
} from './query-detail';

export type ChannelKind = 'email' | 'slack' | 'mattermost';

/** A Channel of the Organization (docs/PRODUCT.md: Channel): named, managed by Admins in Settings. */
export interface AlertChannel {
  id: string;
  name: string;
  kind: ChannelKind;
  /** Email address, Slack channel name (with #) or Mattermost channel id. */
  target: string;
}

/** Channels for the prototype pages (q-… Queries); real Queries use GET /channels. */
export const MOCK_CHANNELS: readonly AlertChannel[] = [
  { id: 'ch-cti', name: 'CTI alerts', kind: 'slack', target: '#cti-alerts' },
  {
    id: 'ch-ops',
    name: 'Ops on Mattermost',
    kind: 'mattermost',
    target: 'k7w3q9zx1m5b8n2c4v6d0f8g1h',
  },
  { id: 'ch-soc', name: 'SOC mailbox', kind: 'email', target: 'soc@example.org' },
];

export interface AlertRuleDraft {
  id: string;
  type: AlertRuleType;
  /** New hit only: the tracked types it fires on (a subset of the Query's Tracked Observable types). */
  newHitTypes?: readonly ObservableType[];
  volume?: VolumeCondition;
  sensitivity?: AnomalySensitivity;
  channel: AlertChannel;
  /** Off rules are kept but do not fire. Undefined = on. */
  enabled?: boolean;
  /** Saved rules: the version to send as If-Match when changing it. */
  version?: string;
  /** Anomaly while it cannot fire yet: the Query's complete Runs of those it needs. */
  learning?: { runs: number; needed: number };
}

/** Rule types in the order the dialog offers them, with a short explanation. */
export const ALERT_RULE_OPTIONS: readonly {
  type: AlertRuleType;
  label: string;
  description: string;
}[] = [
  {
    type: 'new-hit',
    label: 'New hit',
    description: 'An Observable of a tracked type is seen for the first time.',
  },
  {
    type: 'volume-change',
    label: 'Volume change',
    description: 'The Result count rises or drops vs the previous Run.',
  },
  {
    type: 'anomaly',
    label: 'Anomaly',
    description: 'A Run is outside the normal range of the previous 14 Runs.',
  },
  {
    type: 'asset-hit',
    label: 'Asset hit',
    description: 'An Observable of a tracked IP, domain or URL type matches one of your Assets.',
  },
];

export const CHANNEL_KIND_LABELS: Record<ChannelKind, string> = {
  email: 'Email',
  slack: 'Slack',
  mattermost: 'Mattermost',
};

export const CHANNEL_PLACEHOLDERS: Record<ChannelKind, string> = {
  email: 'e.g. soc@example.org',
  slack: 'e.g. #cti-alerts',
  mattermost: 'e.g. 4xp9fdt7pbgium38k5k6w95oqr',
};

export const CHANNEL_HINTS: Record<ChannelKind, string> = {
  email: 'One address. Use a team mailbox to reach several people.',
  slack: 'The channel name, as in Slack. The IntelCron app must be added to the channel.',
  mattermost: 'The 26-character channel id, under View Info in the channel menu.',
};

export const SENSITIVITY_LABELS: Record<AnomalySensitivity, string> = {
  low: 'Low',
  medium: 'Medium',
  high: 'High',
};

export const SENSITIVITY_HINTS: Record<AnomalySensitivity, string> = {
  low: 'Only large outliers: fewer Alerts.',
  medium: 'Clear outliers. A good start.',
  high: 'Small deviations too: more Alerts.',
};

export const VOLUME_DIRECTION_LABELS: Record<VolumeDirection, string> = {
  increase: 'Increase',
  decrease: 'Decrease',
  either: 'Either',
};

/** Normalized target, or an error message. */
export function validateChannelTarget(
  kind: ChannelKind,
  raw: string,
): { ok: true; target: string } | { ok: false; error: string } {
  const value = raw.trim();
  if (!value) {
    return {
      ok: false,
      error: `Enter ${kind === 'email' ? 'an email address' : kind === 'slack' ? 'a Slack channel name' : 'a Mattermost channel id'}.`,
    };
  }
  switch (kind) {
    case 'email':
      return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value)
        ? { ok: true, target: value }
        : { ok: false, error: 'Enter a valid email address.' };
    case 'slack': {
      const name = value.replace(/^#/, '');
      return /^[a-z0-9][a-z0-9._-]{0,79}$/.test(name)
        ? { ok: true, target: `#${name}` }
        : {
            ok: false,
            error: 'Slack channel names use lowercase letters, digits, - _ and . (no spaces).',
          };
    }
    case 'mattermost':
      return /^[a-z0-9]{26}$/.test(value)
        ? { ok: true, target: value }
        : {
            ok: false,
            error: `A Mattermost channel id has 26 lowercase letters and digits; this one has ${value.length} characters.`,
          };
  }
}

/** Threshold error for a Volume change, or null. */
export function volumeThresholdError(volume: VolumeCondition): string | null {
  if (!Number.isInteger(volume.threshold) || volume.threshold < 1) {
    return volume.unit === 'pct'
      ? 'Enter a whole percentage of 1 or more.'
      : 'Enter a whole number of Results of 1 or more.';
  }
  if (volume.unit === 'pct' && volume.direction === 'decrease' && volume.threshold > 99) {
    return 'A drop can be at most 99%.';
  }
  return null;
}

/** "CTI alerts (Slack)". */
export function channelLabel(channel: AlertChannel): string {
  return `${channel.name} (${CHANNEL_KIND_LABELS[channel.kind]})`;
}

const orList = (names: string[]) =>
  names.length > 1
    ? `${names.slice(0, -1).join(', ')} or ${names[names.length - 1]}`
    : (names[0] ?? '');

/** Plain-language condition, e.g. "Results rise by more than 50% vs the previous Run". */
export function describeCondition(
  rule: Pick<AlertRuleDraft, 'type' | 'newHitTypes' | 'volume' | 'sensitivity'>,
): string {
  switch (rule.type) {
    case 'new-hit':
      return `A new ${orList((rule.newHitTypes ?? []).map((t) => OBSERVABLE_TYPE_LABELS[t]))} is seen`;
    case 'volume-change': {
      const v = rule.volume;
      if (!v) return 'The Result count changes vs the previous Run';
      const verb =
        v.direction === 'increase' ? 'rise' : v.direction === 'decrease' ? 'drop' : 'rise or drop';
      const amount =
        v.unit === 'pct' ? `${v.threshold}%` : `${v.threshold.toLocaleString('en')} Results`;
      return `Results ${verb} by more than ${amount} vs the previous Run`;
    }
    case 'anomaly':
      return `Result count is outside the normal range of the previous 14 Runs (${rule.sensitivity ?? 'medium'} sensitivity)`;
    case 'asset-hit':
      return 'An Observable of a tracked IP, domain or URL type matches one of your Assets';
  }
}
