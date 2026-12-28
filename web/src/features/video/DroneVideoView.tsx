import { useEffect, useRef, useState } from 'react';
import { Room, RoomEvent, type RemoteTrack, type RemoteTrackPublication } from 'livekit-client';
import { FreshnessBadge } from '../../freshness/FreshnessBadge';
import { effective, evaluate, formatAge, type Fresh } from '../../freshness/freshness';

export interface VideoFreshnessOverlayProps {
  state: Fresh;
  ageMs: number | null;
}

/**
 * High-contrast overlay so a frozen or disconnected <video> never looks live (§6.4, §6.10).
 */
export function VideoFreshnessOverlay({ state, ageMs }: VideoFreshnessOverlayProps) {
  if (state === 'live') return null;

  const isSevere = state === 'stale' || state === 'disconnected';
  return (
    <div
      role="status"
      data-video-fresh={state}
      className={`pointer-events-none absolute inset-0 flex flex-col items-center justify-center p-4 text-center ${
        isSevere ? 'bg-neutral-950/75 backdrop-blur-[2px]' : 'bg-neutral-950/35'
      }`}
    >
      <span className="text-xl font-bold tracking-tight text-neutral-100">
        {state === 'disconnected'
          ? 'Video disconnected'
          : state === 'unavailable'
            ? 'Video unavailable'
            : state === 'stale'
              ? 'Frozen / Stale video'
              : 'Video delayed'}
      </span>
      {ageMs !== null && state !== 'unavailable' && (
        <span className="mt-1 font-mono text-2xl font-semibold text-amber-300">
          {formatAge(ageMs)}
        </span>
      )}
    </div>
  );
}

interface DroneVideoViewProps {
  incidentId: string;
  targetIdentity: string; // e.g. "drone:sim-a"
  label: string;
  viewerLink: Fresh;
  lowBandwidth?: boolean;
}

/**
 * On-demand LiveKit video viewer with frozen-frame detection via requestVideoFrameCallback (§6.10).
 * Limitation: a camera that keeps sending identical repeated frames is not detected by rVFC.
 */
export function DroneVideoView({
  incidentId,
  targetIdentity,
  label,
  viewerLink,
  lowBandwidth = false,
}: DroneVideoViewProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const lastFrameAtRef = useRef<number | null>(null);
  const [connected, setConnected] = useState(false);
  const [lastFrameAt, setLastFrameAt] = useState<number | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (lowBandwidth) {
      return;
    }

    let cancelled = false;
    let room: Room | null = null;
    let attachedTrack: RemoteTrack | null = null;
    let rvfcHandle: number | null = null;
    const videoEl = videoRef.current;

    const scheduleRVFC = () => {
      if (!videoEl || typeof videoEl.requestVideoFrameCallback !== 'function' || cancelled) return;
      rvfcHandle = videoEl.requestVideoFrameCallback(() => {
        const ts = Date.now();
        lastFrameAtRef.current = ts;
        setLastFrameAt(ts);
        scheduleRVFC();
      });
    };

    const connect = async () => {
      try {
        const res = await fetch(`/api/v1/incidents/${incidentId}/media-token`, {
          method: 'POST',
          credentials: 'same-origin',
        });
        if (!res.ok) {
          if (!cancelled) setError('Unable to get video access.');
          return;
        }
        const data = (await res.json()) as { url: string; token: string };
        if (cancelled) return;

        room = new Room({
          adaptiveStream: true,
          dynacast: true,
        });

        const subscribeTarget = (pub: RemoteTrackPublication, identity: string) => {
          if (identity === targetIdentity && pub.kind === 'video') {
            pub.setSubscribed(true);
          }
        };

        room.on(RoomEvent.TrackPublished, (pub, participant) => {
          subscribeTarget(pub, participant.identity);
        });

        room.on(RoomEvent.TrackSubscribed, (track, _pub, participant) => {
          if (participant.identity !== targetIdentity || track.kind !== 'video') return;
          attachedTrack = track;
          if (videoRef.current) {
            track.attach(videoRef.current);
            scheduleRVFC();
          }
        });

        room.on(RoomEvent.TrackUnsubscribed, (track) => {
          if (track === attachedTrack) {
            track.detach();
            attachedTrack = null;
          }
        });

        room.on(RoomEvent.Disconnected, () => {
          if (!cancelled) setConnected(false);
        });

        await room.connect(data.url, data.token, { autoSubscribe: false });
        if (cancelled) {
          await room.disconnect();
          return;
        }
        setConnected(true);
        setError(null);

        for (const p of room.remoteParticipants.values()) {
          for (const pub of p.trackPublications.values()) {
            subscribeTarget(pub, p.identity);
          }
        }
      } catch {
        if (!cancelled) {
          setConnected(false);
          setError('Video connection lost.');
        }
      }
    };

    void connect();
    const tick = setInterval(() => setNow(Date.now()), 500);

    return () => {
      cancelled = true;
      clearInterval(tick);
      if (rvfcHandle !== null && videoEl && typeof videoEl.cancelVideoFrameCallback === 'function') {
        videoEl.cancelVideoFrameCallback(rvfcHandle);
      }
      attachedTrack?.detach();
      void room?.disconnect();
    };
  }, [incidentId, targetIdentity, lowBandwidth]);

  const ageMs = lastFrameAt === null ? null : Math.max(0, now - lastFrameAt);
  const rawFresh = lowBandwidth
    ? 'unavailable'
    : evaluate('video', ageMs, !connected);
  const freshState = effective(rawFresh, viewerLink);

  return (
    <section className="overflow-hidden rounded-xl border border-neutral-800 bg-neutral-950">
      <header className="flex items-center justify-between border-b border-neutral-800 bg-neutral-900 px-3 py-2">
        <span className="text-xs font-semibold text-neutral-100">{label}</span>
        <FreshnessBadge state={freshState} ageMs={ageMs} />
      </header>

      <div className="relative aspect-video w-full bg-black">
        <video
          ref={videoRef}
          autoPlay
          muted
          playsInline
          className={`h-full w-full object-cover ${
            freshState === 'stale' || freshState === 'disconnected' ? 'opacity-40 grayscale' : ''
          }`}
        />
        <VideoFreshnessOverlay state={freshState} ageMs={ageMs} />
        {error && (
          <p className="absolute right-2 bottom-2 left-2 rounded bg-red-950/90 px-2 py-1 text-center text-xs text-red-100">
            {error}
          </p>
        )}
      </div>
    </section>
  );
}

export default DroneVideoView;
