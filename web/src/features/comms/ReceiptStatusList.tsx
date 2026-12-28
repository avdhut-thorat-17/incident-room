import { FreshnessBadge } from '../../freshness/FreshnessBadge';
import type { Fresh } from '../../freshness/freshness';

export interface RecipientStatus {
  participantId: string;
  callsign: string;
  displayName: string;
  connectionState: Fresh;
  deliveredAt?: string;
  seenAt?: string;
  ackedAt?: string;
  ackResponse?: string;
}

/**
 * Per-recipient delivery status (§6.7).
 * Explicitly notes that "Delivered" means the device received it, not that a person read it.
 */
export function ReceiptStatusList({ recipients }: { recipients: RecipientStatus[] }) {
  return (
    <div className="rounded-lg border border-neutral-800 bg-neutral-900/70 p-2.5 text-xs">
      <p className="mb-1.5 text-[11px] text-neutral-400">
        Delivered means the device received it — not that a person read it.
      </p>
      <ul className="divide-y divide-neutral-800">
        {recipients.map((r) => {
          const stage = r.ackedAt
            ? `Acknowledged${r.ackResponse ? ` · ${r.ackResponse}` : ''}`
            : r.seenAt
              ? 'Seen on screen'
              : r.deliveredAt
                ? 'Delivered (device)'
                : 'Not delivered yet';
          return (
            <li key={r.participantId} className="flex items-center justify-between gap-2 py-1.5">
              <div className="min-w-0">
                <span className="font-mono font-semibold text-amber-400">{r.callsign}</span>{' '}
                <span className="text-neutral-200">{r.displayName}</span>
                <span className="ml-2 text-neutral-400">{stage}</span>
              </div>
              <FreshnessBadge state={r.connectionState} />
            </li>
          );
        })}
      </ul>
    </div>
  );
}
