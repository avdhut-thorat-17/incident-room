import assert from 'node:assert/strict';
import test from 'node:test';
import { FrameQueue } from './faults.ts';

test('FrameQueue buffers during silent stall and flushes in order on resume', () => {
  const q = new FrameQueue();
  const seen = [];
  const deliver = (v) => seen.push(v);

  q.push('a', deliver);
  assert.deepEqual(seen, ['a']);

  q.stalled = true;
  q.push('b', deliver);
  q.push('c', deliver);
  assert.equal(q.size, 2);
  assert.deepEqual(seen, ['a']);

  const flushed = q.flush(deliver);
  assert.equal(flushed, 2);
  assert.deepEqual(seen, ['a', 'b', 'c']);
  assert.equal(q.size, 0);
});
