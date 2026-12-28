import assert from 'node:assert/strict';
import test from 'node:test';
import { loadExpectations } from './expectations.ts';
import {
  ConfirmTracker,
  checkI10AuditRecord,
  checkI1Freshness,
  checkI2VideoMoving,
  checkI3DroneMatch,
  checkI5DeliveryOnce,
  checkI6PrivateLeak,
  checkI7NoFalseSuccess,
  checkI8SingleParticipant,
  checkI9ClosedNoLeak,
} from './invariants.ts';

const exp = loadExpectations();

test('ConfirmTracker requires 3 consecutive samples before failing', () => {
  const ct = new ConfirmTracker(3);
  assert.equal(ct.observe('i1:drone-1', true), false);
  assert.equal(ct.observe('i1:drone-1', true), false);
  assert.equal(ct.observe('i1:drone-1', false), false); // reset on recovery
  assert.equal(ct.observe('i1:drone-1', true), false);
  assert.equal(ct.observe('i1:drone-1', true), false);
  assert.equal(ct.observe('i1:drone-1', true), true);
});

test('Core six invariants (I1, I2, I3, I5, I6, I8) pass healthy and catch violations', () => {
  // I1
  assert.equal(checkI1Freshness('telemetry', 'Drone 1', 4_000, 'Live', exp), null); // inside 3s+2s grace
  assert.equal(checkI1Freshness('telemetry', 'Drone 1', 8_000, 'Live', exp)?.invariant, 'I1');
  assert.equal(checkI1Freshness('telemetry', 'Drone 1', 8_000, 'Stale', exp), null);

  // I2
  assert.equal(checkI2VideoMoving('Drone 1 video', 'Live', true), null);
  assert.equal(checkI2VideoMoving('Drone 1 video', 'Live', false)?.invariant, 'I2');
  assert.equal(checkI2VideoMoving('Drone 1 video', 'Stale', false), null);

  // I3
  assert.equal(checkI3DroneMatch('drone-1', 'drone-1', 'drone-1'), null);
  assert.equal(checkI3DroneMatch('drone-2', 'drone-1', 'drone-2')?.invariant, 'I3');

  // I5
  assert.equal(checkI5DeliveryOnce('police', 'Tank B venting', ['Tank B venting'], 1_000, exp), null);
  assert.equal(checkI5DeliveryOnce('police', 'Tank B venting', ['Tank B venting', 'Tank B venting'], 1_000, exp)?.invariant, 'I5');
  assert.equal(checkI5DeliveryOnce('police', 'Tank B venting', [], 8_000, exp)?.invariant, 'I5');

  // I6
  assert.equal(
    checkI6PrivateLeak('police', 'SECRET-XYZ', { screenMessages: ['hi'], wsPayloads: ['{}'], httpBodies: ['{}'] }),
    null,
  );
  assert.equal(
    checkI6PrivateLeak('police', 'SECRET-XYZ', { screenMessages: [], wsPayloads: ['{"text":"SECRET-XYZ"}'], httpBodies: [] })?.invariant,
    'I6',
  );

  // I8
  assert.equal(checkI8SingleParticipant('Priya', ['F1 Priya', 'P1 Sam']), null);
  assert.equal(checkI8SingleParticipant('Priya', ['F1 Priya', 'F2 Priya'])?.invariant, 'I8');
});

test('Remaining invariants I7, I9, I10 catch planted failure shapes', () => {
  assert.equal(checkI7NoFalseSuccess('firefighter', 'Valve shut', true, false)?.invariant, 'I7');
  assert.equal(checkI9ClosedNoLeak('/api/v1/incidents/x/snapshot', 200)?.invariant, 'I9');
  assert.equal(checkI9ClosedNoLeak('/api/v1/incidents/x/snapshot', 401), null);
  assert.equal(
    checkI10AuditRecord(
      [{ text: 'Evacuate', authorCallsign: 'IC1' }],
      [{ text: 'Evacuate', authorCallsign: 'O1' }],
    )?.invariant,
    'I10',
  );
});
