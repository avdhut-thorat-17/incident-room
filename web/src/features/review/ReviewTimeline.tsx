export interface ReviewEventItem {
  seq: number;
  id: string;
  type: string;
  actorCallsign?: string;
  actorOrg?: string;
  occurredAt: string;
  recordedAt: string;
  dualTimestamp: boolean;
  delaySeconds: number;
  body: string;
}

export interface ReviewParticipantOption {
  id: string;
  callsign: string;
  displayName: string;
}

export interface ReviewTimelineProps {
  events: ReviewEventItem[];
  participants: ReviewParticipantOption[];
  viewAs: string;
  cursorIndex: number;
  onViewAsChange: (participantId: string) => void;
  onScrub: (index: number) => void;
}

/**
 * Post-incident review timeline with "View as participant" selector and scrubber (§6.15, §8).
 * Displays both occurredAt and recordedAt when they differ by more than 5 s.
 */
export function ReviewTimeline({
  events,
  participants,
  viewAs,
  cursorIndex,
  onViewAsChange,
  onScrub,
}: ReviewTimelineProps) {
  const clamped = events.length === 0 ? 0 : Math.min(Math.max(0, cursorIndex), events.length - 1);
  const visible = events.length === 0 ? [] : events.slice(0, clamped + 1);

  return (
    <section
      aria-label="Review timeline"
      className="space-y-3 rounded-xl border border-neutral-800 bg-neutral-900/80 p-3 text-sm text-neutral-100"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-xs font-bold uppercase tracking-wider text-neutral-300">Review Replay</h3>
        <label className="flex items-center gap-2 text-xs text-neutral-300">
          <span>View as</span>
          <select
            aria-label="View as"
            value={viewAs}
            onChange={(e) => onViewAsChange(e.target.value)}
            className="rounded border border-neutral-700 bg-neutral-950 px-2 py-1 text-xs text-white"
          >
            <option value="">All (operator view)</option>
            {participants.map((p) => (
              <option key={p.id} value={p.id}>
                {p.callsign} · {p.displayName}
              </option>
            ))}
          </select>
        </label>
      </div>

      {events.length > 0 && (
        <div className="space-y-1">
          <input
            type="range"
            aria-label="Replay scrubber"
            min={0}
            max={events.length - 1}
            value={clamped}
            onChange={(e) => onScrub(Number(e.target.value))}
            className="w-full accent-amber-400"
          />
          <p className="font-mono text-[11px] text-neutral-400">
            Showing {visible.length}/{events.length} events
          </p>
        </div>
      )}

      <ul className="max-h-80 divide-y divide-neutral-800 overflow-y-auto rounded-lg border border-neutral-800 bg-neutral-950/60">
        {visible.length === 0 ? (
          <li className="px-3 py-4 text-xs text-neutral-400">No events visible at this point.</li>
        ) : (
          visible.map((ev) => (
            <li key={ev.id} className="space-y-0.5 px-3 py-2 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="font-mono font-semibold text-amber-400">#{ev.seq} {ev.type}</span>
                {ev.actorCallsign && (
                  <span className="font-mono text-neutral-300">
                    {ev.actorCallsign}{ev.actorOrg ? ` (${ev.actorOrg})` : ''}
                  </span>
                )}
              </div>
              <p className="font-mono text-[11px] text-neutral-400">
                {ev.dualTimestamp
                  ? `sent ${ev.occurredAt} · received ${ev.recordedAt} (+${ev.delaySeconds}s)`
                  : ev.recordedAt}
              </p>
            </li>
          ))
        )}
      </ul>
    </section>
  );
}
