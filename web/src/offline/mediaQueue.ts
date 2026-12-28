import { resizePhotoWithThumb, type ResizedPhoto } from '../features/media/imageResize';
import type { NetProfileMode } from '../realtime/loadShedding';
import { getOfflineDB, type MediaQueueRecord } from './db';
import { createClientMsgId } from './outbox';

export interface MediaQueueStorage {
  put: (rec: MediaQueueRecord) => Promise<void>;
  listByIncident: (incidentId: string) => Promise<MediaQueueRecord[]>;
  del: (id: string) => Promise<void>;
}

const idbMediaStorage: MediaQueueStorage = {
  async put(rec) {
    const db = await getOfflineDB();
    await db.put('mediaQueue', rec);
  },
  async listByIncident(incidentId) {
    const db = await getOfflineDB();
    return db.getAllFromIndex('mediaQueue', 'by-incident', incidentId);
  },
  async del(id) {
    const db = await getOfflineDB();
    await db.delete('mediaQueue', id);
  },
};

export interface EnqueueMediaParams {
  id?: string;
  incidentId: string;
  clientMsgId?: string;
  category: string;
  filename: string;
  blob: Blob;
  lat?: number;
  lon?: number;
  accuracyM?: number;
  messageEventId?: string;
  composedAtMs?: number;
}

export interface FlushMediaOptions {
  storage?: MediaQueueStorage;
  fetchFn?: typeof fetch;
  nowMs?: () => number;
  mode?: NetProfileMode;
  /** Number of unsent text actions remaining. Media always waits for text (§6.8). */
  pendingTextCount?: number;
  onRejected?: (item: MediaQueueRecord, status: number, message: string) => void;
}

export interface FlushMediaResult {
  uploaded: number;
  remaining: number;
  deferredForText: boolean;
  uploadedVariants: Array<{ id: string; variant: 'full' | 'thumb' }>;
  rejected: Array<{ id: string; status: number; message: string }>;
}

/**
 * Resize images (1600 px + 320 px EXIF-stripping) and persist to IndexedDB mediaQueue (§6.8).
 */
export async function enqueueMedia(
  params: EnqueueMediaParams,
  storage: MediaQueueStorage = idbMediaStorage,
  resizer: (blob: Blob) => Promise<ResizedPhoto> = resizePhotoWithThumb,
): Promise<MediaQueueRecord> {
  let blob = params.blob;
  let thumbBlob: Blob | undefined;
  let mimeType = params.blob.type || 'application/octet-stream';

  if (mimeType.startsWith('image/')) {
    const resized = await resizer(params.blob);
    blob = resized.full;
    thumbBlob = resized.thumb;
    mimeType = 'image/jpeg';
  }

  const clientMsgId = params.clientMsgId ?? createClientMsgId();
  const rec: MediaQueueRecord = {
    id: params.id ?? clientMsgId,
    incidentId: params.incidentId,
    clientMsgId,
    category: params.category,
    filename: params.filename,
    mimeType,
    blob,
    thumbBlob,
    lat: params.lat,
    lon: params.lon,
    accuracyM: params.accuracyM,
    messageEventId: params.messageEventId,
    composedAtMs: params.composedAtMs ?? Date.now(),
    attempts: 0,
    status: 'pending',
  };
  await storage.put(rec);
  return rec;
}

/**
 * Upload queued media for an incident.
 * - Text never waits for media: if pendingTextCount > 0, defers uploads until text finishes.
 * - In low-bandwidth mode, sends thumbnails only when available (§6.8).
 * - On network/5xx error, retains items for resumable retry.
 */
export async function flushMediaQueue(
  incidentId: string,
  opts: FlushMediaOptions = {},
): Promise<FlushMediaResult> {
  const storage = opts.storage ?? idbMediaStorage;
  const fetchFn = opts.fetchFn ?? fetch;
  const nowMs = opts.nowMs ?? Date.now;
  const mode = opts.mode ?? 'normal';
  const pendingTextCount = opts.pendingTextCount ?? 0;

  const items = (await storage.listByIncident(incidentId)).sort(
    (a, b) => a.composedAtMs - b.composedAtMs || a.id.localeCompare(b.id),
  );

  if (pendingTextCount > 0) {
    return {
      uploaded: 0,
      remaining: items.length,
      deferredForText: true,
      uploadedVariants: [],
      rejected: [],
    };
  }

  let uploaded = 0;
  let remaining = items.length;
  const uploadedVariants: FlushMediaResult['uploadedVariants'] = [];
  const rejected: FlushMediaResult['rejected'] = [];

  for (const item of items) {
    const useThumb = mode === 'low' && item.thumbBlob !== undefined;
    const uploadBlob = useThumb && item.thumbBlob ? item.thumbBlob : item.blob;
    const variant: 'full' | 'thumb' = useThumb ? 'thumb' : 'full';

    const form = new FormData();
    form.append('file', uploadBlob, item.filename);
    form.append('kind', item.category);
    form.append('variant', variant);
    form.append('composedAgeMs', String(Math.max(0, nowMs() - item.composedAtMs)));
    if (item.lat !== undefined && item.lon !== undefined) {
      form.append('lat', String(item.lat));
      form.append('lon', String(item.lon));
    }
    if (item.accuracyM !== undefined) {
      form.append('accuracyM', String(item.accuracyM));
    }
    if (item.messageEventId) {
      form.append('messageEventId', item.messageEventId);
    }

    await storage.put({ ...item, status: 'uploading' });

    let res: Response;
    try {
      res = await fetchFn(`/api/v1/incidents/${incidentId}/media`, {
        method: 'POST',
        headers: { 'Idempotency-Key': item.clientMsgId },
        body: form,
        credentials: 'same-origin',
      });
    } catch (err) {
      await storage.put({
        ...item,
        attempts: item.attempts + 1,
        status: 'failed',
        lastError: err instanceof Error ? err.message : 'Network error',
      });
      break;
    }

    if (res.ok) {
      await storage.del(item.id);
      uploaded += 1;
      remaining -= 1;
      uploadedVariants.push({ id: item.id, variant });
      continue;
    }

    if (res.status >= 500 || res.status === 429) {
      await storage.put({
        ...item,
        attempts: item.attempts + 1,
        status: 'failed',
        lastError: `HTTP ${res.status}`,
      });
      break;
    }

    const msg =
      res.status === 403
        ? 'Media not recorded: incident closed or access revoked.'
        : `Media rejected (HTTP ${res.status})`;
    await storage.del(item.id);
    remaining -= 1;
    rejected.push({ id: item.id, status: res.status, message: msg });
    opts.onRejected?.(item, res.status, msg);
  }

  return {
    uploaded,
    remaining,
    deferredForText: false,
    uploadedVariants,
    rejected,
  };
}
