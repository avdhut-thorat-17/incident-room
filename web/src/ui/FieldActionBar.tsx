export interface FieldActionBarProps {
  onReport: () => void;
  onMessage: () => void;
  onDroneView: () => void;
  onNeedHelp: () => void;
  activePanel?: 'map' | 'report' | 'message' | 'drone';
}

/**
 * Phone-first bottom action bar (§8): four large (≥ 56 px) high-contrast buttons
 * usable one-handed with gloves and glare.
 */
export function FieldActionBar({
  onReport,
  onMessage,
  onDroneView,
  onNeedHelp,
  activePanel = 'map',
}: FieldActionBarProps) {
  const baseBtn =
    'flex min-h-[56px] flex-1 flex-col items-center justify-center rounded-xl border text-xs font-bold tracking-wide focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-amber-400 active:scale-[0.98]';

  return (
    <nav
      aria-label="Field actions"
      className="sticky bottom-0 z-30 flex gap-2 border-t border-neutral-800 bg-neutral-950/95 p-2 pb-[calc(0.5rem+env(safe-area-inset-bottom))] backdrop-blur"
    >
      <button
        type="button"
        onClick={onReport}
        aria-pressed={activePanel === 'report'}
        className={`${baseBtn} ${
          activePanel === 'report'
            ? 'border-amber-400 bg-amber-950 text-amber-200'
            : 'border-neutral-700 bg-neutral-900 text-neutral-100'
        }`}
      >
        Report
      </button>
      <button
        type="button"
        onClick={onMessage}
        aria-pressed={activePanel === 'message'}
        className={`${baseBtn} ${
          activePanel === 'message'
            ? 'border-sky-400 bg-sky-950 text-sky-200'
            : 'border-neutral-700 bg-neutral-900 text-neutral-100'
        }`}
      >
        Message
      </button>
      <button
        type="button"
        onClick={onDroneView}
        aria-pressed={activePanel === 'drone'}
        className={`${baseBtn} ${
          activePanel === 'drone'
            ? 'border-emerald-400 bg-emerald-950 text-emerald-200'
            : 'border-neutral-700 bg-neutral-900 text-neutral-100'
        }`}
      >
        Drone view
      </button>
      <button
        type="button"
        onClick={onNeedHelp}
        className={`${baseBtn} border-red-500 bg-red-700 text-white hover:bg-red-600`}
      >
        Need help
      </button>
    </nav>
  );
}
