import { getMockQueryDetail, type MockRun } from './query-detail';
import {
  allFalsePositiveMarks,
  falsePositiveMark,
  isFalsePositiveForAll,
  markFalsePositives,
  newObservablesWithoutFp,
  resetMockFalsePositives,
  unmarkFalsePositives,
} from './false-positives';
import { observableKey } from './org-observables';

describe('False positives (mock)', () => {
  const Q = 'q-danfoss-shodan';
  const OTHER = 'q-danfoss-censys';
  const detail = getMockQueryDetail(Q);
  const observables = detail?.observables ?? [];

  beforeEach(() => resetMockFalsePositives());
  afterEach(() => resetMockFalsePositives());

  it('seeds an Organization-wide honeypot and two marks for the Danfoss Shodan Query', () => {
    const marks = allFalsePositiveMarks();
    expect(marks.filter((m) => m.scope === 'org')).toHaveLength(1);
    expect(marks.filter((m) => m.queryId === Q)).toHaveLength(2);
  });

  it('scopes a mark to one Query unless applied to all Queries', () => {
    const observable = observables.find((i) => !falsePositiveMark(Q, i)) ?? observables[0];
    markFalsePositives(Q, [observable], { reason: 'not-target', orgWide: false });
    expect(falsePositiveMark(Q, observable)?.scope).toBe('query');
    expect(falsePositiveMark(OTHER, observable)).toBeUndefined();

    markFalsePositives(Q, [observable], { reason: 'honeypot', note: '  sensor ', orgWide: true });
    expect(falsePositiveMark(OTHER, observable)).toMatchObject({
      scope: 'org',
      reason: 'honeypot',
      note: 'sensor',
      by: 'jdoe',
    });
    expect(
      allFalsePositiveMarks().filter(
        (m) => m.key === observableKey(observable.type, observable.value),
      ),
    ).toHaveLength(1);

    unmarkFalsePositives(Q, [observable]);
    expect(falsePositiveMark(Q, observable)).toBeUndefined();
    expect(falsePositiveMark(OTHER, observable)).toBeUndefined();
  });

  it('counts an Observable found by several Queries as a false positive only if org-wide or marked by all of them', () => {
    const observable = observables[0];
    const key = observableKey(observable.type, observable.value);
    markFalsePositives(Q, [observable], { reason: 'cdn', orgWide: false });
    expect(isFalsePositiveForAll(key, [Q])).toBe(true);
    expect(isFalsePositiveForAll(key, [Q, OTHER])).toBe(false);
    markFalsePositives(OTHER, [observable], { reason: 'cdn', orgWide: false });
    expect(isFalsePositiveForAll(key, [Q, OTHER])).toBe(true);
  });

  it('subtracts false positives from New Observables of the Run that first saw them', () => {
    if (!detail) throw new Error('missing mock');
    const types = ['ip', 'port', 'domain'] as const;
    const sum = (f: (r: MockRun) => number) => detail.runs.reduce((n, r) => n + f(r), 0);
    const raw = sum((r) => types.reduce((n, t) => n + (r.newByType[t] ?? 0), 0));
    const before = sum(newObservablesWithoutFp(detail, types));
    expect(before).toBeLessThan(raw);

    resetMockFalsePositives();
    unmarkFalsePositives(Q, observables);
    expect(sum(newObservablesWithoutFp(detail, types))).toBe(raw);
  });
});
