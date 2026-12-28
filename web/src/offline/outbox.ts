import { getOfflineDB, type OutboxRecord } from './db';

export interface OutboxStorage {
  put: (rec: OutboxRecord) => Promise<void>;
  listByIncident: (incidentId: string) => Promise<OutboxRecord[]>;
  del: (clientMsgId: string) => Promise<void>;
}

const idbOutboxStorage: OutboxStorage = {
  async put(rec) {
    const db = await getOfflineDB();
    await db.put('outbox', rec);
  },
  async listByIncident(incidentId) {
    const db = await getOfflineDB();
    return db.getAllFromIndex('outbox', 'by-incident', incidentId);
  },
  async del(clientMsgId) {
    const db = await getOfflineDB();
    await db.delete('outbox', clientMsgId);
  },
};

export interface FlushResult {
  sent: number;
  remaining: number;
  rejected: Array<{ clientMsgId: string; status: number; message: string }>;
}

export interface FlushOptions {
  storage?: OutboxStorage;
  fetchFn?: typeof fetch;
  nowMs?: () => number;
  onRejected?: (item: OutboxRecord, status: number, message: string) => void;
}

export function createClientMsgId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `msg-${Date.now()}-${Math.random().toString(16).slice(2, 10)}`;
}

/**
 * Enqueue a durable action for offline-safe idempotent delivery (§6.2, §6.8).
 */
export async function enqueueOutbox(
  params: Omit<OutboxRecord, 'clientMsgId' | 'composedAtMs' | 'attempts'> & {
    clientMsgId?: string;
    composedAtMs?: number;
  },
  storage: OutboxStorage = idbOutboxStorage,
): Promise<OutboxRecord> {
  const rec: OutboxRecord = {
    clientMsgId: params.clientMsgId ?? createClientMsgId(),
    incidentId: params.incidentId,
    kind: params.kind,
    endpoint: params.endpoint,
    method: params.method,
    body: params.body,
    composedAtMs: params.composedAtMs ?? Date.now(),
    attempts: 0,
  };
  await storage.put(rec);
  return rec;
}

/**
 * Flush queued items for an incident strictly in composed order.
 * Sends Idempotency-Key and composedAgeMs so the server records occurred_at and recorded_at (§6.5).
 */
export async function flushOutbox(
  incidentId: string,
  opts: FlushOptions = {},
): Promise<FlushResult> {
  const storage = opts.storage ?? idbOutboxStorage;
  const fetchFn = opts.fetchFn ?? fetch;
  const nowMs = opts.nowMs ?? Date.now;

  const items = (await storage.listByIncident(incidentId)).sort(
    (a, b) => a.composedAtMs - b.composedAtMs || a.clientMsgId.localeCompare(b.clientMsgId),
  );

  let sent = 0;
  let remaining = items.length;
  const rejected: FlushResult['rejected'] = [];

  for (const item of items) {
    const composedAgeMs = Math.max(0, nowMs() - item.composedAtMs);
    const payload = { ...item.body, clientMsgId: item.clientMsgId, composedAgeMs };

    let res: Response;
    try {
      res = await fetchFn(item.endpoint, {
        method: item.method,
        headers: {
          'Content-Type': 'application/json',
          'Idempotency-Key': item.clientMsgId,
        },
        body: JSON.stringify(payload),
        credentials: 'same-origin',
      });
    } catch (err) {
      await storage.put({
        ...item,
        attempts: item.attempts + 1,
        lastError: err instanceof Error ? err.message : 'Network error',
      });
      // Stop on network failure to preserve ordering.
      break;
    }

    if (res.ok) {
      await storage.del(item.clientMsgId);
      sent += 1;
      remaining -= 1;
      continue;
    }

    if (res.status >= 500 || res.status === 429) {
      await storage.put({
        ...item,
        attempts: item.attempts + 1,
        lastError: `HTTP ${res.status}`,
      });
      break;
    }

    // Permanent rejection (e.g. 403 incident closed, 400 validation error):
    // surface honestly instead of silently dropping or infinitely retrying (§6.14).
    const msg = res.status === 403 ? 'Not recorded: incident closed or access revoked.' : `Rejected (HTTP ${res.status})`;
    await storage.del(item.clientMsgId);
    remaining -= 1;
    rejected.push({ clientMsgId: item.clientMsgId, status: res.status, message: msg });
    opts.onRejected?.(item, res.status, msg);
  }

  return { sent, remaining, rejected };
}
