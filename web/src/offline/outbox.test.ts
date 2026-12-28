import { describe, expect, it, vi } from 'vitest';
import type { OutboxRecord } from './db';
import { enqueueOutbox, flushOutbox, type OutboxStorage } from './outbox';

function memoryOutbox(): OutboxStorage {
  const map = new Map<string, OutboxRecord>();
  return {
    async put(rec) {
      map.set(rec.clientMsgId, rec);
    },
    async listByIncident(incidentId) {
      return [...map.values()].filter((r) => r.incidentId === incidentId);
    },
    async del(id) {
      map.delete(id);
    },
  };
}

describe('outbox', () => {
  it('flushes queued items in order with Idempotency-Key and composedAgeMs', async () => {
    const storage = memoryOutbox();
    await enqueueOutbox(
      {
        incidentId: 'inc-1',
        kind: 'message',
        endpoint: '/api/v1/incidents/inc-1/messages',
        method: 'POST',
        body: { text: 'First' },
        clientMsgId: 'k-1',
        composedAtMs: 1_000,
      },
      storage,
    );
    await enqueueOutbox(
      {
        incidentId: 'inc-1',
        kind: 'message',
        endpoint: '/api/v1/incidents/inc-1/messages',
        method: 'POST',
        body: { text: 'Second' },
        clientMsgId: 'k-2',
        composedAtMs: 2_000,
      },
      storage,
    );

    const calls: Array<{ key: string | null; body: Record<string, unknown> }> = [];
    const fetchFn = vi.fn(async (_url: RequestInfo | URL, init?: RequestInit) => {
      const headers = new Headers(init?.headers);
      calls.push({
        key: headers.get('Idempotency-Key'),
        body: JSON.parse(String(init?.body)) as Record<string, unknown>,
      });
      return new Response('{}', { status: 201 });
    });

    const result = await flushOutbox('inc-1', { storage, fetchFn, nowMs: () => 122_000 });
    expect(result.sent).toBe(2);
    expect(result.remaining).toBe(0);
    expect(result.rejected).toEqual([]);
    expect(calls.map((c) => c.key)).toEqual(['k-1', 'k-2']);
    expect(calls[0]?.body.composedAgeMs).toBe(121_000);
    expect(calls[1]?.body.composedAgeMs).toBe(120_000);
  });

  it('halts and keeps remaining items on transient 503 failure', async () => {
    const storage = memoryOutbox();
    await enqueueOutbox(
      {
        incidentId: 'inc-1',
        kind: 'message',
        endpoint: '/api/v1/incidents/inc-1/messages',
        method: 'POST',
        body: { text: 'One' },
        clientMsgId: 'k-1',
        composedAtMs: 100,
      },
      storage,
    );
    await enqueueOutbox(
      {
        incidentId: 'inc-1',
        kind: 'message',
        endpoint: '/api/v1/incidents/inc-1/messages',
        method: 'POST',
        body: { text: 'Two' },
        clientMsgId: 'k-2',
        composedAtMs: 200,
      },
      storage,
    );

    const fetchFn = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response('{}', { status: 200 }))
      .mockResolvedValueOnce(new Response('{}', { status: 503 }));

    const result = await flushOutbox('inc-1', { storage, fetchFn, nowMs: () => 500 });
    expect(result.sent).toBe(1);
    expect(result.remaining).toBe(1);
    const left = await storage.listByIncident('inc-1');
    expect(left).toHaveLength(1);
    expect(left[0]?.clientMsgId).toBe('k-2');
    expect(left[0]?.attempts).toBe(1);
  });

  it('surfaces 403 closed-incident rejection instead of silently dropping', async () => {
    const storage = memoryOutbox();
    await enqueueOutbox(
      {
        incidentId: 'inc-1',
        kind: 'message',
        endpoint: '/api/v1/incidents/inc-1/messages',
        method: 'POST',
        body: { text: 'Late message' },
        clientMsgId: 'k-late',
        composedAtMs: 100,
      },
      storage,
    );
    const onRejected = vi.fn();
    const fetchFn = vi.fn<typeof fetch>().mockResolvedValueOnce(new Response('{}', { status: 403 }));

    const result = await flushOutbox('inc-1', { storage, fetchFn, onRejected, nowMs: () => 500 });
    expect(result.sent).toBe(0);
    expect(result.remaining).toBe(0);
    expect(result.rejected).toHaveLength(1);
    expect(result.rejected[0]?.message).toMatch(/incident closed/i);
    expect(onRejected).toHaveBeenCalledTimes(1);
  });
});
