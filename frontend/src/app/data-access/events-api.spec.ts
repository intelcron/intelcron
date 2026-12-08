import { formatEventTime, toTrendEvent } from './events-api';

describe('Events data access', () => {
  it('shows an Event at the moment the server sends (UTC), in local time', () => {
    const e = toTrendEvent({
      id: 'e1',
      name: 'Advisory',
      date: '2026-11-03T14:30:00Z',
      category: 'advisory',
      createdAt: '',
      updatedAt: '',
    });
    expect(e.date.getTime()).toBe(Date.UTC(2026, 10, 3, 14, 30));
    expect(e.category).toBe('advisory');
    expect(formatEventTime(e.date)).toBe(
      e.date.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }),
    );
  });
});
