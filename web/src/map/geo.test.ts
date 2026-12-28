import { describe, expect, it } from 'vitest';
import { accuracyCirclePolygon } from './geo';

describe('accuracyCirclePolygon', () => {
  it('creates a closed GeoJSON polygon centered on the point', () => {
    const poly = accuracyCirclePolygon(18.52, 73.85, 20, 16);
    const ring = poly.coordinates[0]!;
    expect(ring.length).toBe(17);
    expect(ring[0]![0]).toBeCloseTo(ring[16]![0], 8);
    expect(ring[0]![1]).toBeCloseTo(ring[16]![1], 8);
    // North point should be ~20m north of 18.52
    expect(ring[0]![1] - 18.52).toBeCloseTo(20 / 111_320, 6);
  });
});
