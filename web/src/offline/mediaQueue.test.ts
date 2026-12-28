import { describe, expect, it, vi } from 'vitest';
import type { MediaQueueRecord } from './db';
import { enqueueMedia, flushMediaQueue, type MediaQueueStorage } from './mediaQueue';

function memoryMediaStorage(): MediaQueueStorage {
  const map = new Map<string, MediaQueueRecord>();
  return {
    async put(rec) {
      map.set(rec.id, rec);
    },
    async listByIncident(incidentId) {
      return [...map.values()].filter((r) => r.incidentId === incidentId);
    },
    async del(id) {
      map.delete(id);
    },
  };
}

describe('mediaQueue', () => {
  it('resizes images, defers while text outbox is non-empty, and sends thumb in low mode', async () => {
    const storage = memoryMediaStorage();
    const resizer = vi.fn(async () => ({
      full: new Blob(['full-jpeg-data'], { type: 'image/jpeg' }),
      thumb: new Blob(['thumb'], { type: 'image/jpeg' }),
    }));

    const rec = await enqueueMedia(
      {
        id: 'm-1',
        incidentId: 'inc-1',
        clientMsgId: 'cm-1',
        category: 'photo',
        filename: 'tank.jpg',
        blob: new Blob(['raw-big-image'], { type: 'image/png' }),
        lat: 18.52,
        lon: 73.85,
        composedAtMs: 1_000,
      },
      storage,
      resizer,
    );
    expect(resizer).toHaveBeenCalledTimes(1);
    expect(rec.mimeType).toBe('image/jpeg');
    expect(rec.thumbBlob).toBeDefined();

    // Text before media: defer while text items remain unsent.
    const fetchFn = vi.fn<typeof fetch>().mockResolvedValue(new Response('{}', { status: 201 }));
    const deferred = await flushMediaQueue('inc-1', { storage, fetchFn, pendingTextCount: 2 });
    expect(deferred.deferredForText).toBe(true);
    expect(deferred.uploaded).toBe(0);
    expect(deferred.remaining).toBe(1);
    expect(fetchFn).not.toHaveBeenCalled();

    // Once text is flushed, low mode sends thumbnail only.
    const sent = await flushMediaQueue('inc-1', {
      storage,
      fetchFn,
      pendingTextCount: 0,
      mode: 'low',
      nowMs: () => 11_000,
    });
    expect(sent.deferredForText).toBe(false);
    expect(sent.uploaded).toBe(1);
    expect(sent.uploadedVariants).toEqual([{ id: 'm-1', variant: 'thumb' }]);
    expect(fetchFn).toHaveBeenCalledTimes(1);
  });

  it('retains failed upload for retry on 503', async () => {
    const storage = memoryMediaStorage();
    await enqueueMedia(
      {
        id: 'm-retry',
        incidentId: 'inc-1',
        category: 'clip',
        filename: 'clip.webm',
        blob: new Blob(['webm'], { type: 'video/webm' }),
        composedAtMs: 100,
      },
      storage,
    );

    const fetchFn = vi.fn<typeof fetch>().mockResolvedValueOnce(new Response('{}', { status: 503 }));
    const res = await flushMediaQueue('inc-1', { storage, fetchFn, nowMs: () => 200 });
    expect(res.uploaded).toBe(0);
    expect(res.remaining).toBe(1);
    const items = await storage.listByIncident('inc-1');
    expect(items[0]?.status).toBe('failed');
    expect(items[0]?.attempts).toBe(1);
  });
});
