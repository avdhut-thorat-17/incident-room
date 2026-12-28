import { useEffect } from 'react';

export type PriorityAlertKind = 'order' | 'help' | 'nogo';

export const QUICK_REPLIES = ['Copy', 'Moving', 'Clear', "Can't"] as const;
export type QuickReply = (typeof QUICK_REPLIES)[number];

export interface PriorityAlert {
  id: string;
  kind: PriorityAlertKind;
  title: string;
  text: string;
  senderCallsign: string;
  occurredAt: string;
}

export interface PriorityAlertOverlayProps {
  alert: PriorityAlert | null;
  onReply: (alertId: string, reply: QuickReply) => void;
  repeatMs?: number;
  enableSound?: boolean;
  enableVibrate?: boolean;
}

const KIND_STYLES: Record<PriorityAlertKind, { bg: string; badge: string; label: string }> = {
  order: {
    bg: 'bg-amber-950/95 border-amber-400',
    badge: 'bg-amber-400 text-neutral-950',
    label: 'PRIORITY ORDER',
  },
  help: {
    bg: 'bg-red-950/95 border-red-400',
    badge: 'bg-red-500 text-white',
    label: 'NEED HELP',
  },
  nogo: {
    bg: 'bg-red-950/95 border-red-400',
    badge: 'bg-red-400 text-neutral-950',
    label: 'NO-GO ZONE',
  },
};

function playAlertTone(kind: PriorityAlertKind) {
  try {
    const AudioCtx =
      window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!AudioCtx) return;
    const ctx = new AudioCtx();
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.type = kind === 'help' ? 'sawtooth' : 'triangle';
    osc.frequency.value = kind === 'order' ? 880 : 660;
    gain.gain.value = 0.08;
    osc.connect(gain);
    gain.connect(ctx.destination);
    osc.start();
    osc.stop(ctx.currentTime + 0.18);
    osc.onended = () => {
      void ctx.close();
    };
  } catch {
    // Audio playback may be blocked until user gesture; fail silently.
  }
}

function triggerVibrate(kind: PriorityAlertKind) {
  try {
    if (typeof navigator !== 'undefined' && typeof navigator.vibrate === 'function') {
      navigator.vibrate(kind === 'help' ? [300, 120, 300, 120, 300] : [200, 100, 200]);
    }
  } catch {
    // Ignore unsupported vibration errors.
  }
}

/**
 * Full-screen high-contrast overlay for urgent orders, no-go alerts, and "Need help" (§8, §12 Phase 7).
 * Repeats optional chime and vibration every 15 s until the user sends a one-tap reply.
 */
export function PriorityAlertOverlay({
  alert,
  onReply,
  repeatMs = 15_000,
  enableSound = true,
  enableVibrate = true,
}: PriorityAlertOverlayProps) {
  useEffect(() => {
    if (!alert) return;

    const notify = () => {
      if (enableSound) playAlertTone(alert.kind);
      if (enableVibrate) triggerVibrate(alert.kind);
    };

    notify();
    if (repeatMs <= 0) return;

    const timer = window.setInterval(notify, repeatMs);
    return () => window.clearInterval(timer);
  }, [alert, enableSound, enableVibrate, repeatMs]);

  if (!alert) return null;

  const style = KIND_STYLES[alert.kind];

  return (
    <div
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="priority-alert-title"
      className="fixed inset-0 z-50 flex flex-col justify-between bg-neutral-950/90 p-4 backdrop-blur-sm"
    >
      <div className={`flex flex-1 flex-col justify-between rounded-2xl border-2 p-5 shadow-2xl ${style.bg}`}>
        <div className="space-y-3">
          <div className="flex items-center justify-between gap-2">
            <span className={`rounded px-2.5 py-1 text-xs font-bold tracking-wider ${style.badge}`}>
              {style.label}
            </span>
            <span className="font-mono text-sm font-semibold text-neutral-200">{alert.senderCallsign}</span>
          </div>
          <h2 id="priority-alert-title" className="text-2xl font-bold leading-tight text-white">
            {alert.title}
          </h2>
          <p className="text-lg leading-snug text-neutral-100">{alert.text}</p>
          <p className="font-mono text-xs text-neutral-300">Issued {alert.occurredAt}</p>
        </div>

        <div className="mt-6 grid grid-cols-2 gap-3">
          {QUICK_REPLIES.map((reply) => (
            <button
              key={reply}
              type="button"
              onClick={() => onReply(alert.id, reply)}
              className="min-h-[56px] rounded-xl border border-white/20 bg-neutral-900/90 px-4 py-3 text-base font-bold text-white active:scale-[0.98]"
            >
              {reply}
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}
