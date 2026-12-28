import { useEffect, useState } from 'react';
import { FreshnessBadge } from '../../freshness/FreshnessBadge';
import { evaluate } from '../../freshness/freshness';
import { useRealtimeStore } from '../../realtime/store';

export function formatDuration(elapsedMs: number): string {
  const totalSec = Math.max(0, Math.floor(elapsedMs / 1000));
  const hrs = Math.floor(totalSec / 3600);
  const mins = Math.floor((totalSec % 3600) / 60);
  const secs = totalSec % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(hrs)}:${pad(mins)}:${pad(secs)}`;
}

interface IncidentHeaderProps {
  title: string;
  status: string;
  startedAt: string;
}

/**
 * Top bar showing incident status, running duration (corrected via server clock offset),
 * and the viewer's own connection state (§6.4, §8, FR-2.1).
 */
export function IncidentHeader({ title, status, startedAt }: IncidentHeaderProps) {
  const connected = useRealtimeStore((s) => s.connected);
  const lastServerFrameAt = useRealtimeStore((s) => s.lastServerFrameAt);
  const clockOffsetMs = useRealtimeStore((s) => s.clockOffsetMs);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);

  const linkAgeMs = lastServerFrameAt === null ? null : Math.max(0, now - lastServerFrameAt);
  const viewerLink = evaluate('viewer_link', linkAgeMs, !connected);
  const elapsedMs = now + clockOffsetMs - Date.parse(startedAt);

  return (
    <header className="flex flex-wrap items-center justify-between gap-2 border-b border-neutral-800 bg-neutral-900 px-4 py-3">
      <div className="min-w-0">
        <div className="flex items-center gap-2">
          <span className="rounded bg-amber-500/20 px-2 py-0.5 text-xs font-semibold tracking-wider text-amber-300 uppercase">
            {status}
          </span>
          <span className="font-mono text-sm text-neutral-200" aria-label="Incident duration">
            {formatDuration(elapsedMs)}
          </span>
        </div>
        <h1 className="mt-0.5 truncate text-base font-semibold text-neutral-100">{title}</h1>
      </div>
      <FreshnessBadge state={viewerLink} ageMs={linkAgeMs} />
    </header>
  );
}
