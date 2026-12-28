interface LocationControlsProps {
  sharing: boolean;
  pinMode: boolean;
  wakeLockActive: boolean;
  error: string | null;
  onStart: () => void;
  onStop: () => void;
  onTogglePin: () => void;
}

/**
 * Explicit location consent & manual pin controls (§6.8, §6.11, §9.1).
 * Sharing stops automatically on leave or close.
 */
export function LocationControls({
  sharing,
  pinMode,
  wakeLockActive,
  error,
  onStart,
  onStop,
  onTogglePin,
}: LocationControlsProps) {
  return (
    <div className="rounded-xl border border-neutral-800 bg-neutral-900/90 p-3">
      <div className="flex flex-wrap items-center gap-2">
        {!sharing ? (
          <button
            type="button"
            onClick={onStart}
            className="min-h-11 flex-1 rounded-lg bg-amber-500 px-3 text-sm font-semibold text-neutral-950 active:bg-amber-400"
          >
            Share my location
          </button>
        ) : (
          <button
            type="button"
            onClick={onStop}
            className="min-h-11 flex-1 rounded-lg border border-red-600 bg-red-950/70 px-3 text-sm font-semibold text-red-100"
          >
            Stop sharing
          </button>
        )}

        <button
          type="button"
          onClick={onTogglePin}
          className={`min-h-11 rounded-lg border px-3 text-sm font-medium ${
            pinMode
              ? 'border-amber-400 bg-amber-500/20 text-amber-200'
              : 'border-neutral-700 bg-neutral-800 text-neutral-100'
          }`}
        >
          {pinMode ? 'Tap map to pin…' : 'I am here'}
        </button>
      </div>

      <p className="mt-2 text-xs text-neutral-400">
        {sharing
          ? wakeLockActive
            ? 'Sharing GPS every 10 s. Screen wake lock on — keep app open. Stops on leave or close.'
            : 'Sharing GPS every 10 s. Keep this app open; phones pause GPS when locked.'
          : 'Your location is only shared after you tap Share or drop a manual pin. Stops on leave or close.'}
      </p>

      {error && (
        <p role="alert" className="mt-2 rounded border border-red-700/70 bg-red-950/50 px-2.5 py-1.5 text-xs text-red-200">
          {error}
        </p>
      )}
    </div>
  );
}
