import assert from 'node:assert/strict';
import test from 'node:test';
import { checkMarkerAgainstTruth, haversineMeters } from './map-oracle.ts';

test('haversineMeters and checkMarkerAgainstTruth match §3.2 30m / 3s window', () => {
  const base = { lat: 18.5613, lon: 73.6944 };
  const close = { lat: 18.5614, lon: 73.6944 }; // ~11.1 m north
  const far = { lat: 18.5620, lon: 73.6944 }; // ~77.8 m north

  assert.equal(haversineMeters(base, close) < 15, true);
  assert.equal(haversineMeters(base, far) > 70, true);

  const now = 10_000;
  const truth = [
    { lat: 18.5613, lon: 73.6944, time: 8_500 },
    { lat: 18.5620, lon: 73.6944, time: 4_000 }, // stale truth outside 3s window
  ];

  assert.equal(checkMarkerAgainstTruth(close, truth, now, 30, 3_000).ok, true);
  const bad = checkMarkerAgainstTruth(far, truth, now, 30, 3_000);
  assert.equal(bad.ok, false);
  assert.equal(bad.minDistanceM > 70, true);
});
