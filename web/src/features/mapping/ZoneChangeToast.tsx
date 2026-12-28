interface ZoneChangeToastProps {
  callsign: string;
  label: string;
  version: number;
  onJump?: () => void;
  onDismiss?: () => void;
}

/**
 * Announces zone edits clearly with struck-through previous version indicator (§6.11, §6.13).
 */
export function ZoneChangeToast({ callsign, label, version, onJump, onDismiss }: ZoneChangeToastProps) {
  return (
    <div
      role="status"
      className="flex items-center justify-between gap-2 rounded-lg border border-amber-500 bg-amber-950/90 px-3 py-2 text-xs text-amber-100 shadow-lg"
    >
      <div className="min-w-0">
        <span className="font-mono font-semibold text-amber-300">{callsign}</span>{' '}
        <span className="font-semibold">changed</span> ·{' '}
        {version > 1 && (
          <span className="mr-1 text-neutral-400 line-through">v{version - 1}</span>
        )}
        <span>v{version} {label}</span>
      </div>
      <div className="flex items-center gap-1.5">
        {onJump && (
          <button
            type="button"
            onClick={onJump}
            className="min-h-7 rounded border border-amber-400/70 px-2 text-[11px] font-medium text-amber-100"
          >
            View
          </button>
        )}
        {onDismiss && (
          <button
            type="button"
            onClick={onDismiss}
            className="min-h-7 rounded border border-neutral-600 px-2 text-[11px] text-neutral-200"
          >
            OK
          </button>
        )}
      </div>
    </div>
  );
}
