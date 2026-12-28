import { describe, expect, it } from 'vitest';
import type { CachedSnapshotRecord } from './db';
import {
  clearCachedSnapshot,
  loadCachedSnapshot,
  saveSnapshot,
  type SnapshotStorage,
} from './snapshotCache';

function memoryStorage(): SnapshotStorage {
  const map = new Map<string, CachedSnapshotRecord>();
  return {
    async get(id) {
      return map.get(id);
    },
    async put(rec) {
      map.set(rec.incidentId, rec);
    },
    async del(id) {
      map.delete(id);
    },
  };
}

describe('snapshotCache', () => {
  it('saves and reloads snapshot explicitly marked as disconnected', async () => {
    const storage = memoryStorage();
    await saveSnapshot(
      'inc-1',
      42,
      { status: 'active', label: 'Warehouse fire' },
      '2026-12-28T09:00:00Z',
      storage,
    );

    const loaded = await loadCachedSnapshot<{ status: string; label: string }>('inc-1', storage);
    expect(loaded).not.toBeNull();
    expect(loaded?.seq).toBe(42);
    expect(loaded?.savedAt).toBe('2026-12-28T09:00:00Z');
    expect(loaded?.viewerLink).toBe('disconnected');
    expect(loaded?.data.label).toBe('Warehouse fire');
  });

  it('returns null after wipe on close', async () => {
    const storage = memoryStorage();
    await saveSnapshot('inc-2', 7, { status: 'active' }, '2026-12-28T09:01:00Z', storage);
    await clearCachedSnapshot('inc-2', storage);

    expect(await loadCachedSnapshot('inc-2', storage)).toBeNull();
  });
});
