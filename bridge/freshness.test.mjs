import assert from 'node:assert/strict';
import test from 'node:test';
import { acceptTimestamped, buildTelemetryFrame, isHeartbeatFresh } from './freshness.mjs';

test('acceptTimestamped drops out-of-order readings and computes source age', () => {
  const now = 10_000;
  const first = acceptTimestamped(null, 8_500, now);
  assert.equal(first.accept, true);
  assert.equal(first.ageMs, 1_500);
  assert.equal(first.nextTimestamp, 8_500);

  // Older jittered reading must be dropped.
  const older = acceptTimestamped(first.nextTimestamp, 7_000, now + 500);
  assert.equal(older.accept, false);
  assert.equal(older.nextTimestamp, 8_500);

  // Newer reading accepted.
  const newer = acceptTimestamped(first.nextTimestamp, 9_500, now + 500);
  assert.equal(newer.accept, true);
  assert.equal(newer.ageMs, 1_000);
});

test('battery, attitude, and flight_status stay stale until a fresh heartbeat (<3s) arrives', () => {
  const now = 50_000;
  assert.equal(isHeartbeatFresh(null, now), false);
  assert.equal(isHeartbeatFresh(now - 3_500, now), false);
  assert.equal(isHeartbeatFresh(now - 2_000, now), true);

  const replayed = buildTelemetryFrame(
    {
      name: 'Drone 1',
      lastHeartbeatTs: now - 12_000,
      lastPositionTs: now - 12_000,
      battery: { percent: 80 },
      attitude: { yaw: 90, roll: 0, pitch: 0 },
      flight_status: { flight_status: 'in_flight', mode: 'auto', in_air: true, armed: true },
    },
    now,
  );
  assert.equal(replayed.ageMs, 12_000);
  assert.equal(replayed.fields.heartbeat_fresh, false);
  assert.equal(replayed.fields.battery_stale, true);
  assert.equal(replayed.fields.attitude_stale, true);
  assert.equal(replayed.fields.flight_status_stale, true);

  const fresh = buildTelemetryFrame(
    {
      name: 'Drone 1',
      lastHeartbeatTs: now - 500,
      lastPositionTs: now - 500,
      battery: { percent: 79 },
    },
    now,
  );
  assert.equal(fresh.ageMs, 500);
  assert.equal(fresh.fields.heartbeat_fresh, true);
  assert.equal(fresh.fields.battery_stale, false);
});
