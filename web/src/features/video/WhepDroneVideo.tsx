import { useEffect, useRef, useState } from 'react';
import { FreshnessBadge } from '../../freshness/FreshnessBadge';
import { effective, type Fresh } from '../../freshness/freshness';
import { VideoFreshnessOverlay } from './DroneVideoView';
import { playWhep, type WhepState } from './whep';

export const LOW_FPS_THRESHOLD = 10;
export const LOW_FPS_WINDOW_MS = 3_000;
export const VIDEO_STALE_MS = 5_000;

/**
 * Pure evaluator matching the starter kit freshness contract (§2.3):
 * - No frame since mount / reconnect => 'disconnected' (or 'unavailable' if no URL)
 * - No new frame for > 5 s => 'stale'
 * - Rolling FPS < 10 over the last 3 s => 'delayed' (catches video-stutter at 3 fps)
 * - Reconnect is NOT 'live' until a frame actually advances after reconnect.
 */
export function evaluateWhepFreshness(opts: {
  hasUrl: boolean;
  whepState: WhepState;
  lastFrameAt: number | null;
  connectedAt: number | null;
  frameTimestamps: number[];
  now: number;
}): { state: Fresh; ageMs: number | null; fps: number } {
  if (!opts.hasUrl) {
    return { state: 'unavailable', ageMs: null, fps: 0 };
  }
  const ageMs = opts.lastFrameAt === null ? null : Math.max(0, opts.now - opts.lastFrameAt);
  if (opts.whepState === 'reconnecting' || opts.whepState === 'connecting') {
    return { state: 'disconnected', ageMs, fps: 0 };
  }
  if (opts.lastFrameAt === null || (opts.connectedAt !== null && opts.lastFrameAt < opts.connectedAt)) {
    return { state: 'disconnected', ageMs, fps: 0 };
  }
  if (ageMs !== null && ageMs > VIDEO_STALE_MS) {
    return { state: 'stale', ageMs, fps: 0 };
  }

  const windowStart = opts.now - LOW_FPS_WINDOW_MS;
  const recent = opts.frameTimestamps.filter((t) => t >= windowStart);
  const elapsedSec = opts.connectedAt !== null ? Math.min(LOW_FPS_WINDOW_MS, opts.now - opts.connectedAt) / 1000 : 0;
  const fps = recent.length / (LOW_FPS_WINDOW_MS / 1000);

  if (elapsedSec >= LOW_FPS_WINDOW_MS / 1000 && fps < LOW_FPS_THRESHOLD) {
    return { state: 'delayed', ageMs, fps };
  }

  return { state: 'live', ageMs, fps };
}

export interface WhepDroneVideoProps {
  url: string | null;
  label: string;
  viewerLink: Fresh;
}

/**
 * Plays a starter-kit WHEP stream with §2.5 observation contract:
 * `<video aria-label="<label> video">` + honest freshness state (fps < 10 => Delayed, > 5s => Stale).
 */
export function WhepDroneVideo({ url, label, viewerLink }: WhepDroneVideoProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const frameTimesRef = useRef<number[]>([]);
  const [whepState, setWhepState] = useState<WhepState>('connecting');
  const [connectedAt, setConnectedAt] = useState<number | null>(null);
  const [lastFrameAt, setLastFrameAt] = useState<number | null>(null);
  const [frameTimestamps, setFrameTimestamps] = useState<number[]>([]);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    frameTimesRef.current = [];
    const videoEl = videoRef.current;
    if (!url || !videoEl) {
      return;
    }

    let cancelled = false;
    let rvfcHandle: number | null = null;

    const scheduleRVFC = () => {
      if (cancelled || typeof videoEl.requestVideoFrameCallback !== 'function') return;
      rvfcHandle = videoEl.requestVideoFrameCallback(() => {
        const ts = Date.now();
        setLastFrameAt(ts);
        const cutoff = ts - LOW_FPS_WINDOW_MS;
        frameTimesRef.current = [...frameTimesRef.current.filter((t) => t >= cutoff), ts];
        setFrameTimestamps(frameTimesRef.current);
        scheduleRVFC();
      });
    };

    const stopWhep = playWhep(url, videoEl, (state) => {
      if (cancelled) return;
      setWhepState(state);
      if (state === 'playing') {
        setConnectedAt(Date.now());
        frameTimesRef.current = [];
        setFrameTimestamps([]);
      } else {
        setConnectedAt(null);
      }
    });
    scheduleRVFC();

    const tick = setInterval(() => setNow(Date.now()), 500);
    return () => {
      cancelled = true;
      clearInterval(tick);
      if (rvfcHandle !== null && typeof videoEl.cancelVideoFrameCallback === 'function') {
        videoEl.cancelVideoFrameCallback(rvfcHandle);
      }
      stopWhep();
    };
  }, [url]);

  const evalRes = evaluateWhepFreshness({
    hasUrl: Boolean(url),
    whepState,
    lastFrameAt,
    connectedAt,
    frameTimestamps,
    now,
  });
  const freshState = effective(evalRes.state, viewerLink);

  return (
    <section className="overflow-hidden rounded-xl border border-neutral-800 bg-neutral-950">
      <header className="flex items-center justify-between gap-2 border-b border-neutral-800 bg-neutral-900 px-3 py-2">
        <span className="text-xs font-semibold text-neutral-100">{label}</span>
        <div className="flex items-center gap-2">
          {evalRes.state === 'delayed' && (
            <span className="font-mono text-[11px] text-amber-300">{evalRes.fps.toFixed(1)} fps</span>
          )}
          <FreshnessBadge state={freshState} ageMs={evalRes.ageMs} />
        </div>
      </header>

      <div className="relative aspect-video w-full bg-black">
        <video
          ref={videoRef}
          aria-label={`${label} video`}
          autoPlay
          muted
          playsInline
          className={`h-full w-full object-cover ${
            freshState === 'stale' || freshState === 'disconnected' ? 'opacity-40 grayscale' : ''
          }`}
        />
        <VideoFreshnessOverlay state={freshState} ageMs={evalRes.ageMs} />
      </div>
    </section>
  );
}
