import { formatAge } from '../../freshness/freshness';

export interface MovementAlert {
  id: string;
  participantId: string;
  callsign: string;
  displayName: string;
  kind: 'silent' | 'stationary';
  reasonLabel: string;
  ageMs: number | null;
  lastLat?: number;
  lastLon?: number;
}

interface AlertListProps {
  alerts: MovementAlert[];
}

export function AlertList({ alerts }: AlertListProps) {
  if (alerts.length === 0) return null;

  return (
    <ul className="space-y-2" aria-label="Active alerts">
      {alerts.map((a) => {
        const isSilent = a.kind === 'silent';
        return (
          <li
            key={a.id}
            role="status"
            className={`rounded-lg border px-3 py-2 text-xs ${
              isSilent
                ? 'border-red-600/80 bg-red-950/70 text-red-100'
                : 'border-amber-500/80 bg-amber-950/70 text-amber-100'
            }`}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="font-semibold">
                {isSilent ? '✕ Silent' : '⏸ Stationary'} · {a.callsign} {a.displayName}
              </span>
              {a.ageMs !== null && <span className="font-mono">{formatAge(a.ageMs)}</span>}
            </div>
            <p className="mt-0.5 text-[11px] opacity-90">
              {a.reasonLabel}
              {typeof a.lastLat === 'number' && typeof a.lastLon === 'number'
                ? ` · last ${a.lastLat.toFixed(5)}, ${a.lastLon.toFixed(5)}`
                : ''}
            </p>
          </li>
        );
      })}
    </ul>
  );
}
