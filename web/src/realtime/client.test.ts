import { beforeEach, describe, expect, it } from 'vitest';
import { nextBackoffMs } from './client';
import { useRealtimeStore } from './store';

describe('realtime store and backoff', () => {
  beforeEach(() => {
    useRealtimeStore.getState().reset();
  });

  it('keeps the clock offset sample with lowest RTT', () => {
    const store = useRealtimeStore.getState();
    store.recordPong(1000, 1400, 1300); // rtt 400, offset +100
    expect(useRealtimeStore.getState().clockOffsetMs).toBe(100);

    store.recordPong(2000, 2040, 2050); // rtt 40, offset +30 (better)
    expect(useRealtimeStore.getState().clockOffsetMs).toBe(30);

    store.recordPong(3000, 3500, 4000); // rtt 500 (worse -> ignored)
    expect(useRealtimeStore.getState().clockOffsetMs).toBe(30);
  });

  it('deduplicates events and tolerates intentional seq gaps', () => {
    const store = useRealtimeStore.getState();
    expect(
      store.applyEvent({
        seq: 1,
        id: 'e1',
        type: 'incident.started',
        occurredAt: '2026-12-28T00:00:00Z',
        recordedAt: '2026-12-28T00:00:00Z',
        body: '{}',
      }),
    ).toBe(true);
    expect(
      store.applyEvent({
        seq: 1,
        id: 'e1',
        type: 'incident.started',
        occurredAt: '2026-12-28T00:00:00Z',
        recordedAt: '2026-12-28T00:00:00Z',
        body: '{}',
      }),
    ).toBe(false);
    expect(
      store.applyEvent({
        seq: 4,
        id: 'e4',
        type: 'alert.raised',
        occurredAt: '2026-12-28T00:01:00Z',
        recordedAt: '2026-12-28T00:01:00Z',
        body: '{}',
      }),
    ).toBe(true);

    const next = useRealtimeStore.getState();
    expect(next.events.map((e) => e.seq)).toEqual([1, 4]);
    expect(next.lastSeq).toBe(4);
  });

  it('bounds exponential backoff between 0.5s and 10s', () => {
    expect(nextBackoffMs(0, () => 1)).toBe(500);
    expect(nextBackoffMs(0, () => 0)).toBe(250);
    expect(nextBackoffMs(10, () => 1)).toBe(10_000);
  });
});
