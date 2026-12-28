import type { DroneWarning } from './DroneCard';

interface DroneWarningsBannerProps {
  droneName: string;
  warnings: DroneWarning[];
}

/**
 * Full-width banner shown to everyone viewing drones when a drone is low on battery
 * or reports an active warning (§6.9, §6.13).
 */
export function DroneWarningsBanner({ droneName, warnings }: DroneWarningsBannerProps) {
  if (warnings.length === 0) return null;
  return (
    <div role="alert" className="space-y-1">
      {warnings.map((w) => (
        <div
          key={`${droneName}-${w.code}`}
          className="w-full rounded-lg border border-red-600 bg-red-950/90 px-3.5 py-2 text-xs font-semibold text-red-100"
        >
          {w.code === 'LOW_BATTERY' && typeof w.etaSeconds === 'number'
            ? `${droneName} view ends in about ${w.etaSeconds} s · ${w.message}`
            : `${droneName} · ${w.code}: ${w.message}`}
        </div>
      ))}
    </div>
  );
}
