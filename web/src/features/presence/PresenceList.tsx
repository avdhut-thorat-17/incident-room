import { FreshnessBadge } from '../../freshness/FreshnessBadge';
import { effective, type Fresh } from '../../freshness/freshness';

export interface PresenceMember {
  id: string;
  displayName: string;
  org: string;
  role: string;
  callsign: string;
  leftAt?: string;
  removedAt?: string;
  online?: boolean;
  hidden?: boolean;
  lastSeenAgeMs?: number | null;
}

/**
 * Merges a refreshed participant list without letting a missing "online" field
 * overwrite an already-known presence state.
 */
export function mergeMembers(prev: PresenceMember[], next: PresenceMember[]): PresenceMember[] {
  const prevById = new Map(prev.map((m) => [m.id, m]));
  return next.map((m) => {
    const existing = prevById.get(m.id);
    if (!existing) return m;
    return {
      ...m,
      online: typeof m.online === 'boolean' ? m.online : existing.online,
      hidden: typeof m.hidden === 'boolean' ? m.hidden : existing.hidden,
      lastSeenAgeMs: m.lastSeenAgeMs !== undefined ? m.lastSeenAgeMs : existing.lastSeenAgeMs,
    };
  });
}

interface PresenceListProps {
  members: PresenceMember[];
  viewerLink: Fresh;
}

/**
 * Displays every participant with honest connection reason ("Left", "App in background",
 * "Connection lost") and freshness state (§6.4).
 */
export function PresenceList({ members, viewerLink }: PresenceListProps) {
  return (
    <ul role="list" aria-label="Participants" className="divide-y divide-neutral-800 rounded-xl border border-neutral-800 bg-neutral-900/70">
      {members.map((m) => {
        let statusText = 'Connection lost';
        let freshState: Fresh = 'disconnected';

        if (m.removedAt) {
          statusText = 'Removed';
          freshState = 'unavailable';
        } else if (m.leftAt) {
          statusText = 'Left';
          freshState = 'unavailable';
        } else if (typeof m.online !== 'boolean') {
          statusText = 'Status unknown';
          freshState = 'unavailable';
        } else if (m.online) {
          statusText = m.hidden ? 'App in background' : 'Connected';
          freshState = m.hidden ? 'delayed' : 'live';
        }

        const effectiveState = effective(freshState, viewerLink);

        return (
          <li key={m.id} className="flex items-center justify-between gap-3 px-4 py-3">
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <span className="rounded bg-neutral-800 px-1.5 py-0.5 font-mono text-xs font-semibold text-amber-400">
                  {m.callsign}
                </span>
                <span className="truncate text-sm font-medium text-neutral-100">{m.displayName}</span>
              </div>
              <p className="mt-0.5 text-xs text-neutral-400">
                {m.org} · {m.role} · {statusText}
              </p>
            </div>
            <FreshnessBadge state={effectiveState} ageMs={m.lastSeenAgeMs ?? null} />
          </li>
        );
      })}
    </ul>
  );
}
