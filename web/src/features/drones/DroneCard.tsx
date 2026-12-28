import { FreshnessBadge } from '../../freshness/FreshnessBadge';
import { effective, evaluate, type Fresh } from '../../freshness/freshness';

export interface FieldDescriptor {
  key: string;
  label: string;
  unit?: string;
  kind: string;
}

export interface DroneWarning {
  code: string;
  severity: string;
  etaSeconds?: number;
  message: string;
}

export interface DroneTelemetrySnapshot {
  core?: {
    position?: { lat: number; lon: number; altAglM: number };
    attitude?: { headingDeg: number };
    camera?: { pitchDeg: number; yawDeg: number; hfovDeg: number; vfovDeg: number; mode: string };
    battery?: { pct: number };
    flightState?: string;
  };
  fields?: Record<string, unknown>;
  /** Per-field last-received timestamps (local ms) for independent freshness decay (§6.9). */
  fieldAgesMs?: Record<string, number>;
}

export interface DroneCardProps {
  name: string;
  externalId: string;
  descriptors?: FieldDescriptor[];
  telemetry: DroneTelemetrySnapshot | null;
  overallAgeMs: number | null;
  linkLost: boolean;
  viewerLink: Fresh;
  warnings?: DroneWarning[];
  canSeeViewer?: boolean;
  onDetach?: () => void;
}

function fieldState(ageMs: number | null, linkLost: boolean, viewerLink: Fresh): Fresh {
  return effective(evaluate('telemetry', ageMs, linkLost), viewerLink);
}

/**
 * Renders a drone's core blocks, arbitrary unknown telemetry fields (FR-3.3),
 * warnings, and per-field freshness (§6.4, §6.9).
 */
export function DroneCard({
  name,
  externalId,
  descriptors = [],
  telemetry,
  overallAgeMs,
  linkLost,
  viewerLink,
  warnings = [],
  canSeeViewer,
  onDetach,
}: DroneCardProps) {
  const descByKey = new Map(descriptors.map((d) => [d.key, d]));
  const overallFresh = fieldState(overallAgeMs, linkLost, viewerLink);
  const core = telemetry?.core;
  const fields = telemetry?.fields ?? {};
  const fieldAges = telemetry?.fieldAgesMs ?? {};

  const coreRows: { label: string; value: string | null; key: string }[] = [
    {
      key: 'position',
      label: 'Position',
      value: core?.position
        ? `${core.position.lat.toFixed(5)}, ${core.position.lon.toFixed(5)} · ${core.position.altAglM.toFixed(0)} m AGL`
        : null,
    },
    {
      key: 'battery',
      label: 'Battery',
      value: core?.battery ? `${core.battery.pct.toFixed(1)}%` : null,
    },
    {
      key: 'camera',
      label: 'Camera',
      value: core?.camera
        ? `${core.camera.mode.toUpperCase()} · pitch ${core.camera.pitchDeg.toFixed(0)}°`
        : null,
    },
    {
      key: 'flightState',
      label: 'Flight state',
      value: core?.flightState ?? null,
    },
  ];

  // Combine descriptor keys and any unknown keys reported dynamically (FR-3.3).
  const allKeys = Array.from(new Set([...descriptors.map((d) => d.key), ...Object.keys(fields)]));

  return (
    <article className="rounded-xl border border-neutral-800 bg-neutral-900/80 p-3 text-sm text-neutral-100">
      <header className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <h3 className="truncate font-semibold">{name}</h3>
          <p className="font-mono text-xs text-neutral-400">{externalId}</p>
        </div>
        <div className="flex items-center gap-2">
          <FreshnessBadge state={overallFresh} ageMs={overallAgeMs} />
          {onDetach && (
            <button
              type="button"
              onClick={onDetach}
              className="min-h-8 rounded border border-neutral-700 px-2 text-xs text-neutral-300"
            >
              Detach
            </button>
          )}
        </div>
      </header>

      {canSeeViewer && (
        <p className="mt-2 rounded border border-sky-700 bg-sky-950/60 px-2.5 py-1 text-xs font-medium text-sky-200">
          {name} can see your position
        </p>
      )}

      {warnings.length > 0 && (
        <ul className="mt-2 space-y-1.5" aria-label="Drone warnings">
          {warnings.map((w) => (
            <li
              key={w.code}
              role="alert"
              className="rounded border border-red-600 bg-red-950/80 px-2.5 py-1.5 text-xs font-medium text-red-100"
            >
              {w.code === 'LOW_BATTERY' && typeof w.etaSeconds === 'number'
                ? `${name} view ends in about ${w.etaSeconds} s · ${w.message}`
                : `${w.code}: ${w.message}`}
            </li>
          ))}
        </ul>
      )}

      <dl className="mt-3 divide-y divide-neutral-800/80 text-xs">
        {coreRows.map((row) => {
          const age = fieldAges[row.key] ?? overallAgeMs;
          const st = row.value === null ? 'unavailable' : fieldState(age, linkLost, viewerLink);
          return (
            <div key={row.key} className="flex items-center justify-between gap-2 py-1.5">
              <dt className="text-neutral-400">{row.label}</dt>
              <dd className="flex items-center gap-2">
                <span className="font-mono text-neutral-100">{row.value ?? '—'}</span>
                <FreshnessBadge state={st} ageMs={row.value === null ? null : age} />
              </dd>
            </div>
          );
        })}

        {allKeys.map((key) => {
          const desc = descByKey.get(key);
          const hasValue = Object.prototype.hasOwnProperty.call(fields, key) && fields[key] !== undefined && fields[key] !== null;
          const rawVal = hasValue ? String(fields[key]) : null;
          const unit = desc?.unit ? ` ${desc.unit}` : '';
          const age = fieldAges[key] ?? overallAgeMs;
          const st = hasValue ? fieldState(age, linkLost, viewerLink) : 'unavailable';
          return (
            <div key={key} className="flex items-center justify-between gap-2 py-1.5">
              <dt className="text-neutral-400">{desc?.label ?? key}</dt>
              <dd className="flex items-center gap-2">
                <span className="font-mono text-neutral-100">
                  {rawVal !== null ? `${rawVal}${unit}` : '—'}
                </span>
                <FreshnessBadge state={st} ageMs={hasValue ? age : null} />
              </dd>
            </div>
          );
        })}
      </dl>
    </article>
  );
}
