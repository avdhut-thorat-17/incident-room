import { FreshnessBadge } from '../../freshness/FreshnessBadge';
import type { Fresh } from '../../freshness/freshness';

export interface RollCallParticipant {
  participantId: string;
  callsign: string;
  displayName: string;
  connectionState: Fresh;
  positionState?: Fresh;
  lastLat?: number;
  lastLon?: number;
  lastSeenAt?: string;
  response?: string;
  respondedAt?: string;
}

export interface RollCallCardProps {
  rollcallId: string;
  message: string;
  selfParticipantId: string;
  participants: RollCallParticipant[];
  onAnswer: (rollcallId: string, status: string) => void;
}

/**
 * Roll call card (§12 Phase 7, §6.1 / §6.2).
 * Gives field responders a single large "OK" button and surfaces non-responders with last position & freshness.
 */
export function RollCallCard({
  rollcallId,
  message,
  selfParticipantId,
  participants,
  onAnswer,
}: RollCallCardProps) {
  const selfEntry = participants.find((p) => p.participantId === selfParticipantId);
  const nonResponders = participants.filter((p) => !p.response);
  const responders = participants.filter((p) => Boolean(p.response));

  return (
    <section
      aria-label="Roll call"
      className="space-y-3 rounded-xl border border-amber-500/40 bg-neutral-900/90 p-3 text-sm text-neutral-100"
    >
      <div className="flex items-start justify-between gap-3">
        <div>
          <p className="text-[11px] font-bold uppercase tracking-wider text-amber-400">Roll Call</p>
          <p className="mt-0.5 text-base font-semibold text-white">{message}</p>
        </div>
        <span className="shrink-0 rounded bg-neutral-800 px-2 py-1 font-mono text-xs text-neutral-200">
          {responders.length}/{participants.length} OK
        </span>
      </div>

      {selfEntry && !selfEntry.response ? (
        <button
          type="button"
          onClick={() => onAnswer(rollcallId, 'OK')}
          className="min-h-[56px] w-full rounded-xl bg-emerald-600 px-4 py-3 text-lg font-bold text-white hover:bg-emerald-500 active:scale-[0.99]"
        >
          OK
        </button>
      ) : selfEntry?.response ? (
        <p className="rounded-lg bg-emerald-950/70 px-3 py-2 text-xs font-medium text-emerald-300">
          You answered: {selfEntry.response}
        </p>
      ) : null}

      {nonResponders.length > 0 && (
        <div className="space-y-1.5">
          <p className="text-xs font-semibold text-amber-300">
            Not answered ({nonResponders.length})
          </p>
          <ul className="divide-y divide-neutral-800 rounded-lg border border-neutral-800 bg-neutral-950/50">
            {nonResponders.map((p) => (
              <li key={p.participantId} className="flex items-center justify-between gap-2 px-2.5 py-2 text-xs">
                <div className="min-w-0">
                  <div>
                    <span className="font-mono font-semibold text-amber-400">{p.callsign}</span>{' '}
                    <span className="text-neutral-200">{p.displayName}</span>
                  </div>
                  <p className="mt-0.5 font-mono text-[11px] text-neutral-400">
                    {p.lastLat !== undefined && p.lastLon !== undefined
                      ? `Last: ${p.lastLat.toFixed(5)}, ${p.lastLon.toFixed(5)}`
                      : 'Last position: unknown'}
                  </p>
                </div>
                <FreshnessBadge state={p.positionState ?? p.connectionState} />
              </li>
            ))}
          </ul>
        </div>
      )}

      {responders.length > 0 && (
        <div className="space-y-1.5">
          <p className="text-xs font-semibold text-neutral-400">Answered ({responders.length})</p>
          <ul className="divide-y divide-neutral-800 rounded-lg border border-neutral-800/80 bg-neutral-950/30">
            {responders.map((p) => (
              <li key={p.participantId} className="flex items-center justify-between gap-2 px-2.5 py-1.5 text-xs">
                <div>
                  <span className="font-mono font-semibold text-emerald-400">{p.callsign}</span>{' '}
                  <span className="text-neutral-200">{p.displayName}</span>
                </div>
                <span className="font-mono text-[11px] text-emerald-300">{p.response}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}
