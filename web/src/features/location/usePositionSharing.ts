import { useCallback, useEffect, useRef, useState } from 'react';

export interface PositionUpdate {
  lat: number;
  lon: number;
  accuracyM?: number;
  headingDeg?: number;
  fixAgeMs: number;
  source: 'gps' | 'manual';
}

const POLL_INTERVAL_MS = 10_000;

export function buildFixAgeMs(fixTimestampMs: number, nowMs: number = Date.now()): number {
  return Math.max(0, Math.round(nowMs - fixTimestampMs));
}

interface UsePositionSharingOptions {
  onPosition: (pos: PositionUpdate) => void;
}

/**
 * Manages explicit location consent, 10 s getCurrentPosition polling (reporting age, not wall clock),
 * Screen Wake Lock acquisition while sharing is active, and manual "I am here" pinning (§6.5, §6.8, §6.11).
 */
export function usePositionSharing({ onPosition }: UsePositionSharingOptions) {
  const [sharing, setSharing] = useState(false);
  const [pinMode, setPinMode] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [wakeLockActive, setWakeLockActive] = useState(false);
  const [lastSentAt, setLastSentAt] = useState<number | null>(null);

  const onPositionRef = useRef(onPosition);
  useEffect(() => {
    onPositionRef.current = onPosition;
  }, [onPosition]);

  const wakeLockRef = useRef<WakeLockSentinel | null>(null);

  const releaseWakeLock = useCallback(async (updateState = true) => {
    const sentinel = wakeLockRef.current;
    wakeLockRef.current = null;
    if (updateState) {
      setWakeLockActive(false);
    }
    if (sentinel) {
      try {
        await sentinel.release();
      } catch {
        // Ignore already-released sentinel errors.
      }
    }
  }, []);

  const acquireWakeLock = useCallback(async () => {
    if (!('wakeLock' in navigator) || !navigator.wakeLock) return;
    try {
      const sentinel = await navigator.wakeLock.request('screen');
      wakeLockRef.current = sentinel;
      setWakeLockActive(true);
      sentinel.addEventListener('release', () => {
        if (wakeLockRef.current === sentinel) {
          wakeLockRef.current = null;
          setWakeLockActive(false);
        }
      });
    } catch {
      setWakeLockActive(false);
    }
  }, []);

  const pollOnce = useCallback(() => {
    if (!('geolocation' in navigator) || !navigator.geolocation) {
      setError('Location is not supported by this browser. Use "I am here" to pin manually.');
      return;
    }
    navigator.geolocation.getCurrentPosition(
      (pos) => {
        setError(null);
        const fix: PositionUpdate = {
          lat: pos.coords.latitude,
          lon: pos.coords.longitude,
          accuracyM: Number.isFinite(pos.coords.accuracy) ? pos.coords.accuracy : undefined,
          headingDeg:
            pos.coords.heading !== null && Number.isFinite(pos.coords.heading)
              ? pos.coords.heading
              : undefined,
          fixAgeMs: buildFixAgeMs(pos.timestamp),
          source: 'gps',
        };
        onPositionRef.current(fix);
        setLastSentAt(Date.now());
      },
      (err) => {
        setError(err.message || 'Unable to read GPS location. Try "I am here" instead.');
      },
      { enableHighAccuracy: true, timeout: 8_000, maximumAge: 5_000 },
    );
  }, []);

  useEffect(() => {
    if (!sharing) {
      return;
    }

    const timer = setInterval(pollOnce, POLL_INTERVAL_MS);

    const onVisibility = () => {
      if (!document.hidden) {
        void acquireWakeLock();
        pollOnce();
      }
    };
    document.addEventListener('visibilitychange', onVisibility);

    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisibility);
      void releaseWakeLock(false);
    };
  }, [sharing, pollOnce, acquireWakeLock, releaseWakeLock]);

  const startSharing = useCallback(() => {
    setError(null);
    setPinMode(false);
    setSharing(true);
    void acquireWakeLock();
    pollOnce();
  }, [acquireWakeLock, pollOnce]);

  const stopSharing = useCallback(() => {
    setSharing(false);
    void releaseWakeLock(true);
  }, [releaseWakeLock]);

  const sendManualPin = useCallback((coords: { lat: number; lon: number }) => {
    setError(null);
    setPinMode(false);
    onPositionRef.current({
      lat: coords.lat,
      lon: coords.lon,
      accuracyM: 15,
      fixAgeMs: 0,
      source: 'manual',
    });
    setLastSentAt(Date.now());
  }, []);

  return {
    sharing,
    pinMode,
    setPinMode,
    error,
    wakeLockActive,
    lastSentAt,
    startSharing,
    stopSharing,
    sendManualPin,
  };
}
