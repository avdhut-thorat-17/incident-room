export interface EventPayload {
  seq: number;
  id: string;
  type: string;
  actorId?: string;
  audience?: string[];
  occurredAt: string;
  recordedAt: string;
  clientMsgId?: string;
  body: string;
}

export interface ServerFrame {
  t: 'welcome' | 'snapshot' | 'event' | 'state' | 'pong' | 'bye';
  serverTime?: number;
  participantId?: string;
  t0?: number;
  seq?: number;
  state?: unknown;
  event?: EventPayload;
  kind?: string;
  key?: string;
  ageMs?: number;
  data?: unknown;
  reason?: string;
}

export type ClientFrame =
  | { t: 'hello'; v: 1; lastSeq: number }
  | { t: 'ping'; t0: number }
  | {
      t: 'position';
      lat: number;
      lon: number;
      accuracyM?: number;
      headingDeg?: number;
      fixAgeMs: number;
      source: 'gps' | 'manual';
    }
  | { t: 'cursor'; seq: number }
  | { t: 'seen'; eventIds: string[] }
  | { t: 'visibility'; hidden: boolean }
  | { t: 'netprofile'; mode: 'normal' | 'low' };
