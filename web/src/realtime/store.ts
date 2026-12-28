import { create } from 'zustand';
import type { EventPayload } from './protocol';

export interface EphemeralEntry {
  kind: string;
  key: string;
  ageMs: number;
  receivedAt: number;
  data: unknown;
}

export interface RealtimeState {
  connected: boolean;
  lastServerFrameAt: number | null;
  lastSeq: number;
  clockOffsetMs: number;
  bestRttMs: number | null;
  events: EventPayload[];
  seenIds: Record<string, true>;
  ephemeral: Record<string, EphemeralEntry>;
  byeReason: string | null;

  setConnected: (connected: boolean) => void;
  markServerFrame: (atMs: number) => void;
  recordPong: (t0: number, t1: number, serverTime: number) => void;
  applyEvent: (ev: EventPayload) => boolean;
  applyEphemeral: (kind: string, key: string, ageMs: number, data: unknown, receivedAt: number) => void;
  setBye: (reason: string) => void;
  reset: () => void;
}

const initialState = {
  connected: false,
  lastServerFrameAt: null as number | null,
  lastSeq: 0,
  clockOffsetMs: 0,
  bestRttMs: null as number | null,
  events: [] as EventPayload[],
  seenIds: {} as Record<string, true>,
  ephemeral: {} as Record<string, EphemeralEntry>,
  byeReason: null as string | null,
};

export const useRealtimeStore = create<RealtimeState>((set, get) => ({
  ...initialState,

  setConnected: (connected) => set({ connected }),

  markServerFrame: (atMs) => set({ lastServerFrameAt: atMs }),

  // Keep the clock offset sample with the lowest round-trip time (§6.5).
  recordPong: (t0, t1, serverTime) => {
    const rtt = Math.max(0, t1 - t0);
    const prev = get().bestRttMs;
    if (prev === null || rtt <= prev) {
      const offset = serverTime - (t0 + t1) / 2;
      set({ clockOffsetMs: offset, bestRttMs: rtt });
    }
  },

  // Deduplicate by event ID and sort by seq. Gaps in seq are expected due to private audiences (§6.3).
  applyEvent: (ev) => {
    const state = get();
    if (state.seenIds[ev.id]) {
      return false;
    }
    const nextEvents = [...state.events, ev].sort((a, b) => a.seq - b.seq);
    const nextLastSeq = ev.seq > state.lastSeq ? ev.seq : state.lastSeq;
    set({
      events: nextEvents,
      seenIds: { ...state.seenIds, [ev.id]: true },
      lastSeq: nextLastSeq,
    });
    return true;
  },

  applyEphemeral: (kind, key, ageMs, data, receivedAt) =>
    set((state) => ({
      ephemeral: {
        ...state.ephemeral,
        [`${kind}:${key}`]: { kind, key, ageMs, data, receivedAt },
      },
    })),

  setBye: (reason) => set({ byeReason: reason, connected: false }),

  reset: () => set({ ...initialState }),
}));
