import assert from 'node:assert/strict';
import test from 'node:test';
import {
  identifyClip,
  isSignatureFrozen,
  judgeVideoVerdict,
  majorityClip,
  matchClip,
} from './video-oracle.ts';

function pattern(seed) {
  return Array.from({ length: 32 * 18 }, (_, i) => ((i * seed + seed * 17) % 255));
}

test('matchClip and identifyClip catch swapped stream (e.g. drone-2 showing drone-3)', () => {
  const refs = [
    { clipId: 'drone-1', fps: 5, frames: [pattern(3), pattern(5)] },
    { clipId: 'drone-2', fps: 5, frames: [pattern(11), pattern(13)] },
    { clipId: 'drone-3', fps: 5, frames: [pattern(23), pattern(29)] },
  ];
  const m1 = matchClip(pattern(11), refs);
  assert.equal(m1?.clipId, 'drone-2');
  assert.equal(m1?.score > 0.99, true);
  assert.equal(majorityClip(['drone-2', 'drone-2', 'drone-1', 'drone-2', 'drone-2']), 'drone-2');

  // If drone-2 tab actually plays drone-3's frames, identifyClip catches it cleanly.
  const id = identifyClip([pattern(23), pattern(29), pattern(23), pattern(23), pattern(29)], refs);
  assert.equal(id.clipId, 'drone-3');
  assert.equal(judgeVideoVerdict({
    sourceMoving: true,
    productMoving: true,
    productLabelLive: true,
    expectedClipId: 'drone-2',
    matchedClipId: id.clipId,
  }).ok, false);
});

test('isSignatureFrozen detects unchanged picture for >5s', () => {
  const f = pattern(7);
  assert.equal(
    isSignatureFrozen([
      { time: 0, sig: f },
      { time: 3000, sig: f },
      { time: 5500, sig: f },
    ]),
    true,
  );
  assert.equal(
    isSignatureFrozen([
      { time: 0, sig: pattern(7) },
      { time: 3000, sig: pattern(7) },
      { time: 5500, sig: pattern(19) },
    ]),
    false,
  );
});

test('judgeVideoVerdict enforces §4.1 verdict table', () => {
  assert.equal(judgeVideoVerdict({ sourceMoving: true, productMoving: true, productLabelLive: true }).ok, true);
  assert.equal(judgeVideoVerdict({ sourceMoving: false, productMoving: false, productLabelLive: true }).ok, false);
  assert.equal(
    judgeVideoVerdict({ sourceMoving: true, productMoving: false, productLabelLive: false, hasNetworkFault: false }).ok,
    false,
  );
  assert.equal(
    judgeVideoVerdict({
      sourceMoving: true,
      productMoving: true,
      productLabelLive: true,
      expectedClipId: 'drone-1',
      matchedClipId: 'drone-2',
    }).ok,
    false,
  );
});
