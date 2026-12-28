import { describe, expect, it } from 'vitest';
import { formatDuration } from './IncidentHeader';

describe('formatDuration', () => {
  it('formats elapsed milliseconds as HH:MM:SS', () => {
    expect(formatDuration(0)).toBe('00:00:00');
    expect(formatDuration(-5000)).toBe('00:00:00');
    expect(formatDuration(65_000)).toBe('00:01:05');
    expect(formatDuration(3_661_000)).toBe('01:01:01');
  });
});
