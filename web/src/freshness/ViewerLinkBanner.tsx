import { useEffect, useState } from 'react';
import { evaluate } from './freshness';
import { useRealtimeStore } from '../realtime/store';

function formatClock(ms: number): string {
  const d = new Date(ms);
  return d.toTimeString().slice(0, 8);
}

/**
 * Recomputes viewer-link freshness every second from a local timer so state decays
 * even when no server frames arrive (§6.4).
 */
export function ViewerLinkBanner() {
  const connected = useRealtimeStore((s) => s.connected);
  const lastServerFrameAt = useRealtimeStore((s) => s.lastServerFrameAt);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);

  const ageMs = lastServerFrameAt === null ? null : Math.max(0, now - lastServerFrameAt);
  const state = evaluate('viewer_link', ageMs, !connected);

  if (state === 'live') {
    return null;
  }

  if (state === 'delayed') {
    return (
      <div
        role="status"
        className="w-full border-b border-amber-600 bg-amber-950 px-4 py-2 text-center text-sm font-medium text-amber-100"
      >
        ◐ Connection delayed · last update {Math.floor((ageMs ?? 0) / 1000)} s ago
      </div>
    );
  }

  const asOf = lastServerFrameAt === null ? 'before connecting' : `as of ${formatClock(lastServerFrameAt)}`;
  return (
    <div
      role="alert"
      className="w-full border-b border-red-600 bg-red-950 px-4 py-2.5 text-center text-sm font-semibold text-red-100"
    >
      ✕ You are offline. Everything shown is {asOf}.
    </div>
  );
}
