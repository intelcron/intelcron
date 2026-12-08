import { describeCondition, validateChannelTarget, volumeThresholdError } from './alert-rules';

describe('Alert rule helpers', () => {
  it('validates and normalizes Channel targets', () => {
    expect(validateChannelTarget('slack', 'cti-alerts')).toEqual({
      ok: true,
      target: '#cti-alerts',
    });
    expect(validateChannelTarget('slack', '#CTI Alerts').ok).toBe(false);
    expect(validateChannelTarget('email', 'soc@example.org')).toEqual({
      ok: true,
      target: 'soc@example.org',
    });
    expect(validateChannelTarget('email', 'soc@').ok).toBe(false);
    expect(validateChannelTarget('mattermost', '4xp9fdt7pbgium38k5k6w95oqr').ok).toBe(true);
    expect(validateChannelTarget('mattermost', 'town-square')).toEqual({
      ok: false,
      error:
        'A Mattermost channel id has 26 lowercase letters and digits; this one has 11 characters.',
    });
    expect(validateChannelTarget('email', '  ')).toEqual({
      ok: false,
      error: 'Enter an email address.',
    });
  });

  it('checks Volume change thresholds', () => {
    expect(volumeThresholdError({ direction: 'increase', unit: 'pct', threshold: 250 })).toBeNull();
    expect(volumeThresholdError({ direction: 'decrease', unit: 'pct', threshold: 100 })).toBe(
      'A drop can be at most 99%.',
    );
    expect(volumeThresholdError({ direction: 'either', unit: 'count', threshold: 0 })).toContain(
      'whole number of Results',
    );
  });

  it('describes conditions in plain language', () => {
    expect(describeCondition({ type: 'new-hit', newHitTypes: ['ip', 'domain', 'port'] })).toBe(
      'A new IP, Domain or Port/service is seen',
    );
    expect(
      describeCondition({
        type: 'volume-change',
        volume: { direction: 'either', unit: 'count', threshold: 1500 },
      }),
    ).toBe('Results rise or drop by more than 1,500 Results vs the previous Run');
    expect(describeCondition({ type: 'anomaly', sensitivity: 'high' })).toContain(
      '(high sensitivity)',
    );
  });
});
