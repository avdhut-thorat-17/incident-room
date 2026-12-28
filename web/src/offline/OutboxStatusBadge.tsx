export interface OutboxStatusBadgeProps {
  pendingCount: number;
  rejectedCount?: number;
  onRetry?: () => void;
}

/**
 * Displays honest "Not sent yet" status for queued offline actions (§6.8).
 */
export function OutboxStatusBadge({ pendingCount, rejectedCount = 0, onRetry }: OutboxStatusBadgeProps) {
  if (pendingCount === 0 && rejectedCount === 0) return null;

  return (
    <div
      role="status"
      aria-live="polite"
      className="flex items-center justify-between gap-2 rounded-lg border border-amber-700/70 bg-amber-950/70 px-3 py-1.5 text-xs text-amber-200"
    >
      <span>
        {pendingCount > 0 && `Not sent yet (${pendingCount})`}
        {pendingCount > 0 && rejectedCount > 0 && ' · '}
        {rejectedCount > 0 && `${rejectedCount} not recorded`}
      </span>
      {pendingCount > 0 && onRetry && (
        <button
          type="button"
          onClick={onRetry}
          className="rounded border border-amber-500/60 px-2 py-0.5 font-semibold text-amber-100 hover:bg-amber-900"
        >
          Retry
        </button>
      )}
    </div>
  );
}
