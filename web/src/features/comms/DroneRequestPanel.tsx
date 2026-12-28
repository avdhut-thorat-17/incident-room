export type DroneRequestKind = 'look_here' | 'stay_on_me' | 'show_again';
export type DroneRequestStatus = 'open' | 'accepted' | 'done' | 'declined' | 'cancelled';

export interface DroneRequestItem {
  id: string;
  kind: DroneRequestKind;
  status: DroneRequestStatus;
  requesterCallsign: string;
  droneCallsign?: string;
  targetLabel?: string;
  updatedAt: string;
}

export interface DroneRequestPanelProps {
  requests: DroneRequestItem[];
  inDroneView: boolean;
  activeDroneCallsign?: string;
  canManage: boolean;
  onCreateRequest: (kind: DroneRequestKind) => void;
  onUpdateStatus: (requestId: string, status: DroneRequestStatus) => void;
}

const KIND_LABELS: Record<DroneRequestKind, string> = {
  look_here: 'Look here',
  stay_on_me: 'Stay on us',
  show_again: 'Show again',
};

const STATUS_STYLES: Record<DroneRequestStatus, string> = {
  open: 'bg-amber-950 text-amber-300 border-amber-700',
  accepted: 'bg-sky-950 text-sky-300 border-sky-700',
  done: 'bg-emerald-950 text-emerald-300 border-emerald-700',
  declined: 'bg-red-950 text-red-300 border-red-700',
  cancelled: 'bg-neutral-800 text-neutral-400 border-neutral-700',
};

/**
 * Drone camera request panel (§12 Phase 7 step 5, §13.1).
 * Lets crews request look_here / stay_on_me / show_again and clearly shows "In drone view: yes / no".
 */
export function DroneRequestPanel({
  requests,
  inDroneView,
  activeDroneCallsign,
  canManage,
  onCreateRequest,
  onUpdateStatus,
}: DroneRequestPanelProps) {
  return (
    <section
      aria-label="Drone requests"
      className="space-y-3 rounded-xl border border-neutral-800 bg-neutral-900/80 p-3 text-sm text-neutral-100"
    >
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-xs font-bold uppercase tracking-wider text-neutral-300">Drone Requests</h3>
        <span
          className={`rounded-full border px-2.5 py-0.5 text-xs font-semibold ${
            inDroneView
              ? 'border-emerald-600 bg-emerald-950 text-emerald-300'
              : 'border-neutral-700 bg-neutral-800 text-neutral-300'
          }`}
        >
          In drone view: {inDroneView ? 'yes' : 'no'}
          {inDroneView && activeDroneCallsign ? ` (${activeDroneCallsign})` : ''}
        </span>
      </div>

      <div className="grid grid-cols-3 gap-2">
        {(['look_here', 'stay_on_me', 'show_again'] as const).map((kind) => (
          <button
            key={kind}
            type="button"
            onClick={() => onCreateRequest(kind)}
            className="min-h-[56px] rounded-lg border border-neutral-700 bg-neutral-800 px-2 py-2 text-xs font-semibold text-white hover:bg-neutral-700 active:scale-[0.98]"
          >
            {KIND_LABELS[kind]}
          </button>
        ))}
      </div>

      {requests.length === 0 ? (
        <p className="text-xs text-neutral-400">No active drone requests.</p>
      ) : (
        <ul className="divide-y divide-neutral-800 rounded-lg border border-neutral-800 bg-neutral-950/50">
          {requests.map((req) => (
            <li key={req.id} className="space-y-2 px-2.5 py-2 text-xs">
              <div className="flex items-center justify-between gap-2">
                <div className="min-w-0">
                  <span className="font-semibold text-white">{KIND_LABELS[req.kind]}</span>
                  <span className="ml-1.5 font-mono text-amber-400">{req.requesterCallsign}</span>
                  {req.targetLabel && <span className="ml-1.5 text-neutral-400">· {req.targetLabel}</span>}
                  {req.droneCallsign && <span className="ml-1.5 font-mono text-sky-400">{req.droneCallsign}</span>}
                </div>
                <span className={`rounded border px-1.5 py-0.5 text-[11px] font-medium ${STATUS_STYLES[req.status]}`}>
                  {req.status}
                </span>
              </div>

              {canManage && (req.status === 'open' || req.status === 'accepted') && (
                <div className="flex gap-2">
                  {req.status === 'open' && (
                    <button
                      type="button"
                      onClick={() => onUpdateStatus(req.id, 'accepted')}
                      className="rounded bg-sky-700 px-2.5 py-1 text-[11px] font-semibold text-white hover:bg-sky-600"
                    >
                      Accept
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => onUpdateStatus(req.id, 'done')}
                    className="rounded bg-emerald-700 px-2.5 py-1 text-[11px] font-semibold text-white hover:bg-emerald-600"
                  >
                    Done
                  </button>
                  <button
                    type="button"
                    onClick={() => onUpdateStatus(req.id, 'declined')}
                    className="rounded bg-red-800 px-2.5 py-1 text-[11px] font-semibold text-white hover:bg-red-700"
                  >
                    Decline
                  </button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
