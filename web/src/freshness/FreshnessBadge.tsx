import { formatAge, type Fresh } from './freshness';

const META: Record<Fresh, { icon: string; label: string; className: string }> = {
  live: { icon: '●', label: 'Live', className: 'border-emerald-700 bg-emerald-950/70 text-emerald-200' },
  delayed: { icon: '◐', label: 'Delayed', className: 'border-amber-600 bg-amber-950/70 text-amber-200' },
  stale: { icon: '○', label: 'Stale', className: 'border-neutral-500 bg-neutral-900 text-neutral-200' },
  disconnected: { icon: '✕', label: 'Disconnected', className: 'border-red-600 bg-red-950/80 text-red-200' },
  unavailable: { icon: '—', label: 'Unavailable', className: 'border-neutral-700 bg-neutral-900 text-neutral-400' },
};

interface FreshnessBadgeProps {
  state: Fresh;
  ageMs?: number | null;
}

/**
 * Always shows icon + word + age, never colour alone (§6.4).
 */
export function FreshnessBadge({ state, ageMs = null }: FreshnessBadgeProps) {
  const m = META[state];
  const ageText = ageMs !== null && state !== 'unavailable' ? formatAge(ageMs) : '';
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium ${m.className}`}
      data-fresh={state}
    >
      <span aria-hidden="true">{m.icon}</span>
      <span>{m.label}</span>
      {ageText && (
        <>
          <span aria-hidden="true">·</span>
          <span className="font-mono">{ageText}</span>
        </>
      )}
    </span>
  );
}
