import { describe, expect, it } from 'vitest';
import { buildFixAgeMs } from './usePositionSharing';

describe('buildFixAgeMs', () => {
  it('computes non-negative age from device fix timestamp', () => {
    expect(buildFixAgeMs(10_000, 12_500)).toBe(2_500);
    expect(buildFixAgeMs(15_000, 12_500)).toBe(0);
  });
});
