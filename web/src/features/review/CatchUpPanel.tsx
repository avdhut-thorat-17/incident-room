export interface CatchUpData {
  title: string;
  status: string;
  durationSeconds: number;
  activeFeatures: Array<{ id: string; callsign: string; kind: string; label: string; version: number }>;
  openOrders: Array<{ seq: number; id: string; actorCallsign?: string; recordedAt: string; body: string }>;
  openRequests: Array<{ id: string; kind: string; status: string }>;
  lastKeyEvents: Array<{ seq: number; id: string; type: string; recordedAt: string }>;
  participants: Array<{ id: string; callsign: string; displayName: string; org: string; role: string }>;
}

function formatDuration(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = seconds % 60;
  return `${m}m ${String(s).padStart(2, '0')}s`;
}

/**
 * Rule-based catch-up panel for late joiners (§6.15). No LLM involved.
 */
export function CatchUpPanel({ summary }: { summary: CatchUpData }) {
  return (
    <section
      aria-label="Catch-up summary"
      className="space-y-3 rounded-xl border border-neutral-800 bg-neutral-900/90 p-3 text-xs text-neutral-100"
    >
      <div className="flex items-center justify-between gap-2">
        <div>
          <p className="text-[11px] font-bold uppercase tracking-wider text-sky-400">Catch-Up</p>
          <h3 className="text-sm font-bold text-white">{summary.title}</h3>
        </div>
        <span className="rounded bg-neutral-800 px-2 py-1 font-mono text-[11px] uppercase">
          {summary.status} · {formatDuration(summary.durationSeconds)}
        </span>
      </div>

      <div className="grid grid-cols-2 gap-2 text-[11px]">
        <div className="rounded-lg border border-neutral-800 bg-neutral-950/60 p-2">
          <p className="font-semibold text-neutral-400">Here now</p>
          <p className="mt-0.5 text-base font-bold text-white">{summary.participants.length}</p>
        </div>
        <div className="rounded-lg border border-neutral-800 bg-neutral-950/60 p-2">
          <p className="font-semibold text-neutral-400">Open orders / requests</p>
          <p className="mt-0.5 text-base font-bold text-amber-300">
            {summary.openOrders.length} / {summary.openRequests.length}
          </p>
        </div>
      </div>

      {summary.activeFeatures.length > 0 && (
        <div>
          <p className="mb-1 font-semibold text-neutral-300">Active zones & markers</p>
          <ul className="flex flex-wrap gap-1.5">
            {summary.activeFeatures.map((f) => (
              <li key={f.id} className="rounded border border-neutral-700 bg-neutral-800 px-2 py-0.5 font-mono">
                {f.callsign} · {f.label}
              </li>
            ))}
          </ul>
        </div>
      )}

      <div>
        <p className="mb-1 font-semibold text-neutral-300">Last {summary.lastKeyEvents.length} key events</p>
        {summary.lastKeyEvents.length === 0 ? (
          <p className="text-neutral-400">No key events recorded yet.</p>
        ) : (
          <ul className="divide-y divide-neutral-800 rounded-lg border border-neutral-800 bg-neutral-950/50">
            {summary.lastKeyEvents.map((ev) => (
              <li key={ev.id} className="flex items-center justify-between gap-2 px-2 py-1 font-mono text-[11px]">
                <span className="text-amber-300">#{ev.seq} {ev.type}</span>
                <span className="text-neutral-400">{ev.recordedAt}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}
