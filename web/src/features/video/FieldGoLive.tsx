import { useCallback, useEffect, useRef, useState } from 'react';
import { Room, VideoPresets } from 'livekit-client';

const SEGMENT_MS = 10_000;

export function pickVideoMimeType(): string | undefined {
  if (typeof MediaRecorder === 'undefined') return undefined;
  for (const mime of ['video/webm;codecs=vp8,opus', 'video/webm', 'video/mp4']) {
    if (MediaRecorder.isTypeSupported(mime)) return mime;
  }
  return undefined;
}

interface FieldGoLiveProps {
  incidentId: string;
  lowBandwidth?: boolean;
  onClipReady?: (blob: Blob, mime: string) => void;
}

/**
 * Publishes phone camera/mic to the incident LiveKit room and records standalone 10 s
 * MediaRecorder segments (stop and restart each cycle so each clip plays alone, §6.10).
 */
export function FieldGoLive({ incidentId, lowBandwidth = false, onClipReady }: FieldGoLiveProps) {
  const [live, setLive] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [segmentsSent, setSegmentsSent] = useState(0);

  const roomRef = useRef<Room | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const recorderRef = useRef<MediaRecorder | null>(null);
  const segmentTimerRef = useRef<ReturnType<typeof setInterval> | null>(null);

  const stopAll = useCallback(() => {
    if (segmentTimerRef.current !== null) {
      clearInterval(segmentTimerRef.current);
      segmentTimerRef.current = null;
    }
    if (recorderRef.current && recorderRef.current.state !== 'inactive') {
      recorderRef.current.stop();
    }
    recorderRef.current = null;
    if (streamRef.current) {
      streamRef.current.getTracks().forEach((t) => t.stop());
      streamRef.current = null;
    }
    if (roomRef.current) {
      void roomRef.current.disconnect();
      roomRef.current = null;
    }
    setLive(false);
  }, []);

  useEffect(() => stopAll, [stopAll]);

  const uploadClip = useCallback(
    (blob: Blob) => {
      const mime = blob.type || 'video/webm';
      if (onClipReady) {
        onClipReady(blob, mime);
        setSegmentsSent((n) => n + 1);
        return;
      }
      const fd = new FormData();
      fd.append('kind', 'clip');
      fd.append('file', blob, `field-${Date.now()}.webm`);
      void fetch(`/api/v1/incidents/${incidentId}/media`, {
        method: 'POST',
        credentials: 'same-origin',
        body: fd,
      }).then((res) => {
        if (res.ok) setSegmentsSent((n) => n + 1);
      });
    },
    [incidentId, onClipReady],
  );

  const startSegment = useCallback(
    (stream: MediaStream) => {
      if (typeof MediaRecorder === 'undefined') return;
      const mimeType = pickVideoMimeType();
      const recorder = mimeType ? new MediaRecorder(stream, { mimeType }) : new MediaRecorder(stream);
      const chunks: BlobPart[] = [];
      recorder.ondataavailable = (ev) => {
        if (ev.data.size > 0) chunks.push(ev.data);
      };
      recorder.onstop = () => {
        if (chunks.length > 0) {
          uploadClip(new Blob(chunks, { type: recorder.mimeType || 'video/webm' }));
        }
      };
      recorder.start();
      recorderRef.current = recorder;
    },
    [uploadClip],
  );

  const goLive = async () => {
    setError(null);
    try {
      const res = await fetch(`/api/v1/incidents/${incidentId}/media-token`, {
        method: 'POST',
        credentials: 'same-origin',
      });
      if (!res.ok) {
        setError('Could not start live video (check role or video server).');
        return;
      }
      const data = (await res.json()) as { url: string; token: string };

      const preset = lowBandwidth ? VideoPresets.h360 : VideoPresets.h720;
      const stream = await navigator.mediaDevices.getUserMedia({
        video: {
          facingMode: 'environment',
          width: preset.resolution.width,
          height: preset.resolution.height,
        },
        audio: true,
      });
      streamRef.current = stream;

      const room = new Room({ adaptiveStream: true, dynacast: true });
      roomRef.current = room;
      await room.connect(data.url, data.token, { autoSubscribe: false });
      for (const track of stream.getTracks()) {
        await room.localParticipant.publishTrack(track);
      }

      startSegment(stream);
      segmentTimerRef.current = setInterval(() => {
        if (recorderRef.current && recorderRef.current.state !== 'inactive') {
          recorderRef.current.stop();
        }
        if (streamRef.current) {
          startSegment(streamRef.current);
        }
      }, SEGMENT_MS);

      setLive(true);
    } catch {
      stopAll();
      setError('Camera permission denied or LiveKit unreachable.');
    }
  };

  return (
    <div className="rounded-xl border border-neutral-800 bg-neutral-900/80 p-3">
      <div className="flex items-center justify-between gap-2">
        <button
          type="button"
          onClick={live ? stopAll : () => void goLive()}
          className={`min-h-12 flex-1 rounded-lg px-4 text-sm font-semibold ${
            live
              ? 'border border-red-600 bg-red-950/80 text-red-100'
              : 'bg-sky-500 text-neutral-950 active:bg-sky-400'
          }`}
        >
          {live ? 'Stop live view' : 'Go live'}
        </button>
        {live && (
          <span className="rounded bg-red-600 px-2 py-1 text-xs font-bold text-white uppercase">
            Live · {segmentsSent} clips
          </span>
        )}
      </div>
      {error && (
        <p role="alert" className="mt-2 rounded border border-red-700 bg-red-950/60 px-2.5 py-1.5 text-xs text-red-200">
          {error}
        </p>
      )}
    </div>
  );
}
