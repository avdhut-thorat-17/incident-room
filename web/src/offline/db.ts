import { openDB, type DBSchema, type IDBPDatabase } from 'idb';

export interface CachedSnapshotRecord {
  incidentId: string;
  seq: number;
  savedAt: string;
  data: unknown;
}

export interface OutboxRecord {
  clientMsgId: string;
  incidentId: string;
  kind: 'message' | 'feature' | 'ack' | 'rollcall_answer' | 'request';
  endpoint: string;
  method: 'POST' | 'PATCH' | 'DELETE';
  body: Record<string, unknown>;
  composedAtMs: number;
  attempts: number;
  lastError?: string;
}

export interface MediaQueueRecord {
  id: string;
  incidentId: string;
  clientMsgId: string;
  category: string;
  filename: string;
  mimeType: string;
  blob: Blob;
  thumbBlob?: Blob;
  lat?: number;
  lon?: number;
  accuracyM?: number;
  messageEventId?: string;
  composedAtMs: number;
  attempts: number;
  status: 'pending' | 'uploading' | 'failed';
  lastError?: string;
}

interface IncidentRoomDB extends DBSchema {
  snapshots: {
    key: string;
    value: CachedSnapshotRecord;
  };
  outbox: {
    key: string;
    value: OutboxRecord;
    indexes: { 'by-incident': string };
  };
  mediaQueue: {
    key: string;
    value: MediaQueueRecord;
    indexes: { 'by-incident': string };
  };
}

const DB_NAME = 'incident-room-offline';
const DB_VERSION = 1;

let dbPromise: Promise<IDBPDatabase<IncidentRoomDB>> | null = null;

export function getOfflineDB(): Promise<IDBPDatabase<IncidentRoomDB>> {
  if (!dbPromise) {
    dbPromise = openDB<IncidentRoomDB>(DB_NAME, DB_VERSION, {
      upgrade(db) {
        if (!db.objectStoreNames.contains('snapshots')) {
          db.createObjectStore('snapshots', { keyPath: 'incidentId' });
        }
        if (!db.objectStoreNames.contains('outbox')) {
          const store = db.createObjectStore('outbox', { keyPath: 'clientMsgId' });
          store.createIndex('by-incident', 'incidentId');
        }
        if (!db.objectStoreNames.contains('mediaQueue')) {
          const store = db.createObjectStore('mediaQueue', { keyPath: 'id' });
          store.createIndex('by-incident', 'incidentId');
        }
      },
    });
  }
  return dbPromise;
}

/**
 * Wipe all locally cached data for an incident on `bye closed|removed` (§6.8, §6.14).
 */
export async function wipeIncidentData(incidentId: string): Promise<void> {
  const db = await getOfflineDB();
  const tx = db.transaction(['snapshots', 'outbox', 'mediaQueue'], 'readwrite');
  await tx.objectStore('snapshots').delete(incidentId);

  const outboxKeys = await tx.objectStore('outbox').index('by-incident').getAllKeys(incidentId);
  for (const key of outboxKeys) {
    await tx.objectStore('outbox').delete(key);
  }

  const mediaKeys = await tx.objectStore('mediaQueue').index('by-incident').getAllKeys(incidentId);
  for (const key of mediaKeys) {
    await tx.objectStore('mediaQueue').delete(key);
  }

  await tx.done;
}
