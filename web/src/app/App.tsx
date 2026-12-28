import { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { JoinScreen, type JoinedSession } from '../features/access/JoinScreen';
import { IncidentHeader } from '../features/incident/IncidentHeader';
import { LocationControls } from '../features/location/LocationControls';
import { usePositionSharing, type PositionUpdate } from '../features/location/usePositionSharing';
import { PresenceList, type PresenceMember } from '../features/presence/PresenceList';
import { FieldActionBar } from '../ui/FieldActionBar';
import { ViewerLinkBanner } from '../freshness/ViewerLinkBanner';
import { effective, evaluate } from '../freshness/freshness';
import type { ParticipantMarkerData } from '../map/IncidentMap';
import { RealtimeClient } from '../realtime/client';
import { useRealtimeStore } from '../realtime/store';

// Lazy-load MapLibre so the join screen stays well under 100 KB gzip (§8).
const IncidentMap = lazy(() => import('../map/IncidentMap'));

function readInitialInviteToken(): string | null {
  if (typeof window === 'undefined') return null;
  if (!window.location.pathname.startsWith('/j')) return null;
  const hash = window.location.hash.replace(/^#/, '').trim();
  if (!hash) return null;
  window.history.replaceState(null, '', window.location.pathname);
  return hash;
}

interface SnapshotPosition {
  participantId: string;
  lat: number;
  lon: number;
  accuracyM?: number;
  headingDeg?: number;
  source: 'gps' | 'manual';
  ageMs: number;
}

function ActiveRoom({ session }: { session: JoinedSession }) {
  const connected = useRealtimeStore((s) => s.connected);
  const lastServerFrameAt = useRealtimeStore((s) => s.lastServerFrameAt);
  const ephemeral = useRealtimeStore((s) => s.ephemeral);
  const events = useRealtimeStore((s) => s.events);
  const clientRef = useRef<RealtimeClient | null>(null);

  const [status, setStatus] = useState(session.incident.status);
  const [members, setMembers] = useState<PresenceMember[]>([
    {
      id: session.participant.id,
      displayName: session.participant.displayName,
      org: session.participant.org,
      role: session.participant.role,
      callsign: session.participant.callsign,
      online: true,
    },
  ]);
  const [seedPositions, setSeedPositions] = useState<Record<string, { data: SnapshotPosition; at: number }>>({});
  const [now, setNow] = useState(() => Date.now());

  const handlePosition = useCallback((pos: PositionUpdate) => {
    clientRef.current?.sendPosition(pos);
  }, []);

  const location = usePositionSharing({ onPosition: handlePosition });

  useEffect(() => {
    const client = new RealtimeClient({ incidentId: session.incident.id });
    clientRef.current = client;
    client.start();

    let cancelled = false;
    void fetch(`/api/v1/incidents/${session.incident.id}/snapshot`, { credentials: 'same-origin' })
      .then((res) => (res.ok ? res.json() : null))
      .then(
        (
          data: {
            incident?: { status: string };
            participants?: PresenceMember[];
            positions?: SnapshotPosition[];
          } | null,
        ) => {
          if (cancelled || !data) return;
          if (data.incident?.status) setStatus(data.incident.status);
          if (Array.isArray(data.participants)) setMembers(data.participants);
          if (Array.isArray(data.positions)) {
            const loadedAt = Date.now();
            const map: Record<string, { data: SnapshotPosition; at: number }> = {};
            for (const p of data.positions) {
              map[p.participantId] = { data: p, at: loadedAt };
            }
            setSeedPositions(map);
          }
        },
      )
      .catch(() => {
        // Offline / retry handled by realtime client.
      });

    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => {
      cancelled = true;
      clearInterval(timer);
      client.stop();
      clientRef.current = null;
    };
  }, [session.incident.id]);

  const latestStatusEvent = [...events].reverse().find((e) => e.type === 'incident.status_changed');
  let displayedStatus = status;
  if (latestStatusEvent) {
    try {
      const parsed = JSON.parse(latestStatusEvent.body) as { status?: string };
      if (parsed.status) displayedStatus = parsed.status;
    } catch {
      // Ignore malformed body.
    }
  }

  const linkAgeMs = lastServerFrameAt === null ? null : Math.max(0, now - lastServerFrameAt);
  const viewerLink = evaluate('viewer_link', linkAgeMs, !connected);

  const enrichedMembers = members.map((m) => {
    const pres = ephemeral[`presence:${m.id}`];
    if (!pres || typeof pres.data !== 'object' || pres.data === null) return m;
    const d = pres.data as { online?: boolean; hidden?: boolean; lastSeenMs?: number };
    return {
      ...m,
      online: d.online ?? m.online,
      hidden: d.hidden ?? m.hidden,
      lastSeenAgeMs: typeof d.lastSeenMs === 'number' ? Math.max(0, now - d.lastSeenMs) : null,
    };
  });

  const markers: ParticipantMarkerData[] = [];
  for (const m of enrichedMembers) {
    const eph = ephemeral[`position:${m.id}`];
    const seed = seedPositions[m.id];

    let lat: number | undefined;
    let lon: number | undefined;
    let accuracyM: number | undefined;
    let headingDeg: number | undefined;
    let source: 'gps' | 'manual' = 'gps';
    let ageMs: number | null = null;

    if (eph && typeof eph.data === 'object' && eph.data !== null) {
      const d = eph.data as {
        lat?: number;
        lon?: number;
        accuracyM?: number;
        headingDeg?: number;
        source?: 'gps' | 'manual';
      };
      if (typeof d.lat === 'number' && typeof d.lon === 'number') {
        lat = d.lat;
        lon = d.lon;
        accuracyM = d.accuracyM;
        headingDeg = d.headingDeg;
        source = d.source ?? 'gps';
        ageMs = eph.ageMs + Math.max(0, now - eph.receivedAt);
      }
    } else if (seed) {
      lat = seed.data.lat;
      lon = seed.data.lon;
      accuracyM = seed.data.accuracyM;
      headingDeg = seed.data.headingDeg;
      source = seed.data.source;
      ageMs = seed.data.ageMs + Math.max(0, now - seed.at);
    }

    if (lat === undefined || lon === undefined) continue;
    const sourceFresh = evaluate('position', ageMs, !m.online);
    markers.push({
      id: m.id,
      callsign: m.callsign,
      displayName: m.displayName,
      lat,
      lon,
      accuracyM,
      headingDeg,
      source,
      fresh: effective(sourceFresh, viewerLink),
      ageMs,
      hidden: m.hidden,
    });
  }

  return (
    <div className="flex min-h-dvh flex-col bg-neutral-950 text-neutral-100">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded focus:bg-amber-400 focus:px-3 focus:py-2 focus:text-sm focus:font-bold focus:text-neutral-950"
      >
        Skip to content
      </a>
      <IncidentHeader
        title={session.incident.title}
        status={displayedStatus}
        startedAt={session.incident.startedAt}
      />
      <ViewerLinkBanner />
      <main id="main-content" className="mx-auto flex w-full max-w-5xl flex-1 flex-col gap-4 p-4 lg:flex-row">
        <div className="flex h-[55dvh] min-h-80 flex-1 flex-col gap-3 lg:h-auto">
          <Suspense
            fallback={
              <div className="flex h-full items-center justify-center rounded-xl border border-neutral-800 bg-neutral-900 text-sm text-neutral-400">
                Loading map…
              </div>
            }
          >
            <IncidentMap
              participants={markers}
              onSelectPoint={location.pinMode ? location.sendManualPin : undefined}
            />
          </Suspense>
          <LocationControls
            sharing={location.sharing}
            pinMode={location.pinMode}
            wakeLockActive={location.wakeLockActive}
            error={location.error}
            onStart={location.startSharing}
            onStop={location.stopSharing}
            onTogglePin={() => location.setPinMode((v) => !v)}
          />
        </div>
        <aside aria-label="Participants" className="w-full lg:w-80">
          <h2 className="mb-2 text-xs font-semibold tracking-wider text-neutral-400 uppercase">
            Participants ({enrichedMembers.length})
          </h2>
          <PresenceList members={enrichedMembers} viewerLink={viewerLink} />
        </aside>
      </main>
      <FieldActionBar
        onReport={() => {
          location.setPinMode(true);
        }}
        onMessage={() => {
          document.getElementById('main-content')?.scrollIntoView({ behavior: 'smooth' });
        }}
        onDroneView={() => {
          document.getElementById('main-content')?.scrollIntoView({ behavior: 'smooth' });
        }}
        onNeedHelp={() => {
          void fetch(`/api/v1/incidents/${session.incident.id}/messages`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            credentials: 'same-origin',
            body: JSON.stringify({ text: 'I need help at my last known position.', priority: 'help' }),
          }).catch(() => {
            // Offline outbox handles retries.
          });
        }}
      />
    </div>
  );
}

export function App() {
  const [inviteToken] = useState<string | null>(() => readInitialInviteToken());
  const [session, setSession] = useState<JoinedSession | null>(null);

  if (session) {
    return <ActiveRoom session={session} />;
  }

  if (inviteToken) {
    return <JoinScreen token={inviteToken} onJoined={setSession} />;
  }

  return (
    <main className="flex min-h-dvh flex-col items-center justify-center bg-neutral-950 px-6 text-center text-neutral-100">
      <h1 className="text-3xl font-semibold tracking-tight">Incident Room</h1>
      <p className="mt-3 max-w-md text-base text-neutral-300">
        Shared live incident response. Open an invite link to join an active incident.
      </p>
      <p className="mt-8 text-xs text-neutral-400">
        Supplements radio and agency command systems. Not a safety-certified system.
      </p>
    </main>
  );
}
