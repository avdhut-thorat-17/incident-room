import { getOfflineDB, type CachedSnapshotRecord } from './db';

export interface DisconnectedSnapshot<T = unknown> {
  incidentId: string;
  seq: number;
  savedAt: string;
  data: T;
  /** Cached snapshots are always rendered as disconnected until live data arrives (§6.4, §6.8). */
  viewerLink: 'disconnected';
}

export interface SnapshotStorage {
  get: (incidentId: string) => Promise<CachedSnapshotRecord | undefined>;
  put: (record: CachedSnapshotRecord) => Promise<void>;
  del: (incidentId: string) => Promise<void>;
}

const idbStorage: SnapshotStorage = {
  async get(incidentId) {
    const db = await getOfflineDB();
    return db.get('snapshots', incidentId);
  },
  async put(record) {
    const db = await getOfflineDB();
    await db.put('snapshots', record);
  },
  async del(incidentId) {
    const db = await getOfflineDB();
    await db.delete('snapshots', incidentId);
  },
};

export async function saveSnapshot(
  incidentId: string,
  seq: number,
  data: unknown,
  savedAt: string = new Date().toISOString(),
  storage: SnapshotStorage = idbStorage,
): Promise<void> {
  await storage.put({ incidentId, seq, savedAt, data });
}

export async function loadCachedSnapshot<T = unknown>(
  incidentId: string,
  storage: SnapshotStorage = idbStorage,
): Promise<DisconnectedSnapshot<T> | null> {
  const rec = await storage.get(incidentId);
  if (!rec) return null;
  return {
    incidentId: rec.incidentId,
    seq: rec.seq,
    savedAt: rec.savedAt,
    data: rec.data as T,
    viewerLink: 'disconnected',
  };
}

export async function clearCachedSnapshot(
  incidentId: string,
  storage: SnapshotStorage = idbStorage,
): Promise<void> {
  await storage.del(incidentId);
}
