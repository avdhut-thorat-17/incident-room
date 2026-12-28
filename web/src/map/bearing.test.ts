import { describe, expect, it } from 'vitest';
import { distanceAndBearing } from './bearing';

describe('distanceAndBearing', () => {
  it('computes due north distance and bearing', () => {
    const res = distanceAndBearing(
      { lat: 18.52, lon: 73.85 },
      { lat: 18.52 + 200 / 111_320, lon: 73.85 },
    );
    expect(res.distanceM).toBeGreaterThanOrEqual(198);
    expect(res.distanceM).toBeLessThanOrEqual(202);
    expect(res.bearingDeg).toBe(0);
    expect(res.cardinal).toBe('N');
  });

  it('computes due east bearing', () => {
    const res = distanceAndBearing({ lat: 18.52, lon: 73.85 }, { lat: 18.52, lon: 73.852 });
    expect(res.bearingDeg).toBe(90);
    expect(res.cardinal).toBe('E');
  });
});
