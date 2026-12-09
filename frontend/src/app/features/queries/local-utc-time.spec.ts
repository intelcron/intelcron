import { localUtcTime } from './local-utc-time';

describe('localUtcTime', () => {
  it('shows a Schedule time in local time with its UTC time', () => {
    const at = new Date(Date.UTC(2026, 11, 8, 14, 37));
    const result = localUtcTime(at);
    if (at.getTimezoneOffset() === 0) {
      expect(result).toBe('Dec 8, 14:37 UTC');
    } else {
      expect(result).toMatch(/^Dec \d+, \d\d:\d\d \((Dec 8, )?14:37 UTC\)$/);
      expect(
        result.startsWith(`Dec ${at.getDate()}, ${String(at.getHours()).padStart(2, '0')}:37`),
      ).toBe(true);
    }
  });

  it('names the UTC date when it differs from the local date', () => {
    // 23:30 UTC is the next day east of UTC and the same day west of it, at any offset of at least 30 minutes.
    const at = new Date(Date.UTC(2026, 11, 8, 23, 30));
    const offset = at.getTimezoneOffset();
    if (offset < 0 && offset <= -30) {
      expect(localUtcTime(at)).toMatch(/^Dec 9, \d\d:\d\d \(Dec 8, 23:30 UTC\)$/);
    } else if (offset === 0) {
      expect(localUtcTime(at)).toBe('Dec 8, 23:30 UTC');
    }
  });
});
