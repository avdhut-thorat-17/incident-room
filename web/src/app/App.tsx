import { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { JoinScreen, type JoinedSession } from '../features/access/JoinScreen';
import { DroneCard, type DroneTelemetrySnapshot, type FieldDescriptor } from '../features/drones/DroneCard';
import { IncidentHeader } from '../features/incident/IncidentHeader';
import { LocationControls } from '../features/location/LocationControls';
import { usePositionSharing, type PositionUpdate } from '../features/location/usePositionSharing';
import { PresenceList, mergeMembers, type PresenceMember } from '../features/presence/PresenceList';
import { WhepDroneVideo } from '../features/video/WhepDroneVideo';
import { ViewerLinkBanner } from '../freshness/ViewerLinkBanner';
import { effective, evaluate } from '../freshness/freshness';
import type { DroneMarkerData, ParticipantMarkerData } from '../map/IncidentMap';
import { RealtimeClient } from '../realtime/client';
import { useRealtimeStore } from '../realtime/store';
import { FieldActionBar } from '../ui/FieldActionBar';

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

interface DroneDTO {
  id: string;
  externalId: string;
  name: string;
  descriptors?: FieldDescriptor[];
  detachedAt?: string;
}

interface DroneEphemeralPayload {
  core?: DroneTelemetrySnapshot['core'];
  fields?: Record<string, unknown>;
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
  const [drones, setDrones] = useState<DroneDTO[]>([]);
  const [selectedDroneId, setSelectedDroneId] = useState<string | null>(null);
  const [seedPositions, setSeedPositions] = useState<Record<string, { data: SnapshotPosition; at: number }>>({});
  const [msgDraft, setMsgDraft] = useState('');
  const [msgTarget, setMsgTarget] = useState('');
  const [msgPriority, setMsgPriority] = useState<'normal' | 'order'>('normal');
  const [sendStatus, setSendStatus] = useState<{ text: string; state: 'pending' | 'sent' | 'failed' } | null>(null);
  const [ackedIds, setAckedIds] = useState<Record<string, boolean>>({});
  const [clientFlag, setClientFlag] = useState('');
  const [now, setNow] = useState(() => Date.now());

  const handlePosition = useCallback((pos: PositionUpdate) => {
    clientRef.current?.sendPosition(pos);
  }, []);

  const location = usePositionSharing({ onPosition: handlePosition });

  const refreshDrones = useCallback(async () => {
    try {
      const res = await fetch(`/api/v1/incidents/${session.incident.id}/drones`, { credentials: 'same-origin' });
      if (!res.ok) return;
      const data = (await res.json()) as { drones?: DroneDTO[] };
      if (!Array.isArray(data.drones)) return;
      const active = data.drones.filter((d) => !d.detachedAt);
      setDrones(active);
      setSelectedDroneId((prev) => (prev && active.some((d) => d.id === prev) ? prev : (active[0]?.id ?? null)));
    } catch {
      // Ignore transient errors.
    }
  }, [session.incident.id]);

  useEffect(() => {
    const client = new RealtimeClient({ incidentId: session.incident.id });
    clientRef.current = client;
    client.start();

    let cancelled = false;
    void fetch('/api/v1/client-flags', { credentials: 'same-origin' })
      .then((res) => (res.ok ? res.json() : null))
      .then((data: { flag?: string } | null) => {
        if (!cancelled && typeof data?.flag === 'string') setClientFlag(data.flag);
      })
      .catch(() => undefined);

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

    void fetch(`/api/v1/incidents/${session.incident.id}/messages`, { credentials: 'same-origin' })
      .then((res) => (res.ok ? res.json() : null))
      .then((data: { messages?: Array<{ incidentId: string; seq: number; id: string; type: string; actorId?: string; audience?: string[]; occurredAt: string; recordedAt: string; body: string }> } | null) => {
        if (cancelled || !data || !Array.isArray(data.messages)) return;
        const store = useRealtimeStore.getState();
        for (const msg of data.messages) {
          store.applyEvent(msg);
        }
      })
      .catch(() => {
        // Ignore transient errors.
      });

    void fetch(`/api/v1/incidents/${session.incident.id}/drones`, { credentials: 'same-origin' })
      .then((res) => (res.ok ? res.json() : null))
      .then((data: { drones?: DroneDTO[] } | null) => {
        if (cancelled || !data || !Array.isArray(data.drones)) return;
        const active = data.drones.filter((d) => !d.detachedAt);
        setDrones(active);
        setSelectedDroneId((prev) => (prev && active.some((d) => d.id === prev) ? prev : (active[0]?.id ?? null)));
      })
      .catch(() => {
        // Ignore transient errors.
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

  // Refresh participant list whenever join/leave/remove events arrive on WS (caught by private.spec.ts!).
  const membershipVersion = events.reduce(
    (acc, e) =>
      e.type === 'participant.joined' || e.type === 'participant.left' || e.type === 'participant.removed'
        ? acc + 1
        : acc,
    0,
  );
  useEffect(() => {
    if (membershipVersion === 0) return;
    let cancelled = false;
    void fetch(`/api/v1/incidents/${session.incident.id}/participants`, { credentials: 'same-origin' })
      .then((res) => (res.ok ? res.json() : null))
      .then((data: { participants?: PresenceMember[] } | null) => {
        if (!cancelled && data && Array.isArray(data.participants)) {
          const next = data.participants;
          setMembers((prev) => mergeMembers(prev, next));
        }
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [membershipVersion, session.incident.id]);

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
        ageMs = clientFlag === 'h02' ? eph.ageMs : eph.ageMs + Math.max(0, now - eph.receivedAt);
      }
    } else if (seed) {
      lat = seed.data.lat;
      lon = seed.data.lon;
      accuracyM = seed.data.accuracyM;
      headingDeg = seed.data.headingDeg;
      source = seed.data.source;
      ageMs = clientFlag === 'h02' ? seed.data.ageMs : seed.data.ageMs + Math.max(0, now - seed.at);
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

  const droneMarkers: DroneMarkerData[] = [];
  const droneViews = drones.map((d, idx) => {
    const eph = ephemeral[`drone:${d.id}`];
    const data = (eph?.data ?? {}) as DroneEphemeralPayload;
    const ageMs = eph ? eph.ageMs + Math.max(0, now - eph.receivedAt) : null;
    const rawFresh = evaluate('telemetry', ageMs, !connected);
    const fresh = effective(rawFresh, viewerLink);
    const pos = data.core?.position;
    if (pos && typeof pos.lat === 'number' && typeof pos.lon === 'number') {
      // b03: shift position to wrong slot when bug flag is active (mirrors index-keyed marker bug).
      const markerLat = clientFlag === 'b03' ? pos.lat + (idx === 0 ? 0.002 : -0.002) : pos.lat;
      droneMarkers.push({
        id: clientFlag === 'b03' ? String(idx) : d.id,
        name: d.name,
        lat: markerLat,
        lon: pos.lon,
        headingDeg: data.core?.attitude?.headingDeg,
        fresh,
        ageMs,
      });
    }
    const videoUrl =
      typeof data.fields?.video_url === 'string' && data.fields.video_enabled !== false
        ? data.fields.video_url
        : null;
    return { dto: d, data, ageMs, fresh, videoUrl };
  });

  const activeDrone = droneViews.find((d) => d.dto.id === selectedDroneId) ?? droneViews[0] ?? null;

  const messageEvents = events.filter((e) => e.type === 'message.sent' || e.type === 'alert.raised');

  const sendMessage = async () => {
    const text = msgDraft.trim();
    if (!text) return;
    setMsgDraft('');
    const key = crypto.randomUUID();
    const bodyObj: Record<string, unknown> = { text, priority: msgPriority };
    if (msgTarget) {
      bodyObj.audienceIds = [msgTarget];
    }
    setSendStatus({ text, state: clientFlag === 'b01' ? 'sent' : 'pending' });
    const postOnce = async (idemKey: string) =>
      fetch(`/api/v1/incidents/${session.incident.id}/messages`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Idempotency-Key': idemKey,
        },
        credentials: 'same-origin',
        body: JSON.stringify(bodyObj),
      });

    try {
      let res: Response;
      try {
        res = await postOnce(key);
      } catch {
        // b06: generates a fresh key on retry instead of reusing the original Idempotency-Key.
        res = await postOnce(clientFlag === 'b06' ? crypto.randomUUID() : key);
      }
      if (clientFlag === 'b01') {
        return;
      }
      if (res.ok) {
        setSendStatus({ text, state: 'sent' });
      } else {
        setSendStatus({ text, state: 'failed' });
      }
    } catch {
      if (clientFlag !== 'b01') {
        setSendStatus({ text, state: 'failed' });
      }
    }
  };

  const ackOrder = async (eventId: string) => {
    try {
      const res = await fetch(`/api/v1/incidents/${session.incident.id}/messages/${eventId}/ack`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin',
        body: JSON.stringify({ response: 'Copy' }),
      });
      if (res.ok) {
        setAckedIds((prev) => ({ ...prev, [eventId]: true }));
      }
    } catch {
      // ignore transient error
    }
  };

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
      <main id="main-content" className="mx-auto flex w-full max-w-7xl flex-1 flex-col gap-4 p-4 lg:flex-row">
        <aside aria-label="Participants" className="w-full space-y-4 lg:w-72">
          <div>
            <h2 className="mb-2 text-xs font-semibold tracking-wider text-neutral-400 uppercase">
              Participants ({enrichedMembers.length})
            </h2>
            <PresenceList members={enrichedMembers} viewerLink={viewerLink} />
          </div>

          <section aria-label="Messages section" className="space-y-2">
            <h2 className="text-xs font-semibold tracking-wider text-neutral-400 uppercase">Messages</h2>
            <div
              role="log"
              aria-label="Messages"
              className="max-h-56 space-y-1.5 overflow-y-auto rounded-xl border border-neutral-800 bg-neutral-900/70 p-2.5 text-xs"
            >
              {messageEvents.length === 0 ? (
                <p className="text-neutral-400">No messages yet.</p>
              ) : (
                messageEvents.map((ev) => {
                  let text = ev.body;
                  let callsign = '';
                  let priority = 'normal';
                  let isPrivate = Array.isArray(ev.audience) && ev.audience.length > 0;
                  try {
                    const parsed = JSON.parse(ev.body) as {
                      text?: string;
                      priority?: string;
                      sender?: { callsign?: string };
                    };
                    text = parsed.text ?? ev.body;
                    priority = parsed.priority ?? 'normal';
                    callsign = parsed.sender?.callsign ?? '';
                  } catch {
                    // keep raw string
                  }
                  if (ev.audience && ev.audience.length > 0) isPrivate = true;
                  return (
                    <div
                      key={ev.id}
                      className={`rounded px-2 py-1.5 ${
                        priority === 'order' ? 'border border-amber-500/60 bg-amber-950/50' : 'bg-neutral-950/60'
                      }`}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          {callsign && <span className="mr-1.5 font-mono font-semibold text-amber-400">{callsign}</span>}
                          {isPrivate && (
                            <span className="mr-1.5 rounded bg-neutral-800 px-1 py-0.5 text-[10px] text-sky-300">DM</span>
                          )}
                          {priority === 'order' && (
                            <span className="mr-1.5 rounded bg-amber-500 px-1 py-0.5 text-[10px] font-bold text-neutral-950">ORDER</span>
                          )}
                          <span className="text-neutral-100">{text}</span>
                        </div>
                        {priority === 'order' && (
                          <div className="relative shrink-0">
                            <button
                              type="button"
                              onClick={() => void ackOrder(ev.id)}
                              disabled={Boolean(ackedIds[ev.id])}
                              className="shrink-0 rounded bg-emerald-700 px-2 py-1 text-[11px] font-bold text-white disabled:bg-emerald-900 disabled:text-emerald-200"
                            >
                              {ackedIds[ev.id] ? 'Acknowledged' : 'Acknowledge'}
                            </button>
                            {clientFlag === 'b02' && (
                              <div aria-hidden="true" className="absolute inset-0 z-40 bg-transparent lg:hidden" />
                            )}
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })
              )}
            </div>
            {sendStatus && (
              <p role="status" className="text-[11px] text-neutral-300">
                {sendStatus.state === 'pending'
                  ? 'Not sent yet — sending…'
                  : sendStatus.state === 'sent'
                    ? 'Sent'
                    : 'Not sent yet — failed'}
              </p>
            )}
            <div className="flex gap-2">
              <select
                aria-label="Send to"
                value={msgTarget}
                onChange={(e) => setMsgTarget(e.target.value)}
                className="min-h-9 flex-1 rounded-lg border border-neutral-700 bg-neutral-900 px-2 text-xs text-white"
              >
                <option value="">Everyone</option>
                {enrichedMembers
                  .filter((m) => m.id !== session.participant.id)
                  .map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.callsign} · {m.displayName}
                    </option>
                  ))}
              </select>
              <select
                aria-label="Priority"
                value={msgPriority}
                onChange={(e) => setMsgPriority(e.target.value as 'normal' | 'order')}
                className="min-h-9 rounded-lg border border-neutral-700 bg-neutral-900 px-2 text-xs text-white"
              >
                <option value="normal">Normal</option>
                <option value="order">Order</option>
              </select>
            </div>
            <div className="flex gap-2">
              <input
                type="text"
                aria-label="Message text"
                value={msgDraft}
                onChange={(e) => setMsgDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void sendMessage();
                }}
                placeholder="Send message…"
                className="min-h-10 flex-1 rounded-lg border border-neutral-700 bg-neutral-900 px-3 text-xs text-white"
              />
              <button
                type="button"
                onClick={() => void sendMessage()}
                className="min-h-10 rounded-lg bg-sky-700 px-3 text-xs font-semibold text-white hover:bg-sky-600"
              >
                Send
              </button>
            </div>
          </section>
        </aside>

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
              drones={droneMarkers}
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

        <aside aria-label="Drones and video" className="w-full space-y-3 lg:w-80">
          <div className="flex items-center justify-between">
            <h2 className="text-xs font-semibold tracking-wider text-neutral-400 uppercase">
              Drones ({droneViews.length})
            </h2>
            <button
              type="button"
              onClick={() => void refreshDrones()}
              className="rounded border border-neutral-700 px-2 py-0.5 text-[11px] text-neutral-300 hover:bg-neutral-800"
            >
              Refresh
            </button>
          </div>

          {droneViews.length > 0 && (
            <div className="flex flex-wrap gap-1.5" role="tablist" aria-label="Select drone">
              {droneViews.map((d) => (
                <button
                  key={d.dto.id}
                  type="button"
                  role="tab"
                  aria-selected={activeDrone?.dto.id === d.dto.id}
                  onClick={() => setSelectedDroneId(d.dto.id)}
                  className={`rounded-lg border px-2.5 py-1 text-xs font-semibold ${
                    activeDrone?.dto.id === d.dto.id
                      ? 'border-sky-400 bg-sky-950 text-sky-200'
                      : 'border-neutral-700 bg-neutral-900 text-neutral-300'
                  }`}
                >
                  {d.dto.name}
                </button>
              ))}
            </div>
          )}

          {activeDrone ? (
            <>
              <WhepDroneVideo
                url={clientFlag === 'b04' ? (droneViews[0]?.videoUrl ?? null) : activeDrone.videoUrl}
                label={activeDrone.dto.name}
                viewerLink={viewerLink}
              />
              <DroneCard
                name={activeDrone.dto.name}
                externalId={activeDrone.dto.externalId}
                descriptors={activeDrone.dto.descriptors ?? []}
                telemetry={activeDrone.data}
                overallAgeMs={activeDrone.ageMs}
                linkLost={!connected}
                viewerLink={viewerLink}
              />
            </>
          ) : (
            <p className="rounded-xl border border-neutral-800 bg-neutral-900/70 p-3 text-xs text-neutral-400">
              No drones attached yet. Attach drones from the bridge via POST /api/v1/incidents/{'{id}'}/drones.
            </p>
          )}
        </aside>
      </main>
      <FieldActionBar
        onReport={() => {
          location.setPinMode(true);
        }}
        onMessage={() => {
          document.querySelector<HTMLInputElement>('input[aria-label="Message text"]')?.focus();
        }}
        onDroneView={() => {
          document.querySelector<HTMLElement>('aside[aria-label="Drones and video"]')?.scrollIntoView({ behavior: 'smooth' });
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
  const [inviteToken, setInviteToken] = useState<string | null>(() => readInitialInviteToken());
  const [session, setSession] = useState<JoinedSession | null>(() => {
    if (typeof window === 'undefined') return null;
    try {
      const raw = window.sessionStorage.getItem('ir_active_session');
      return raw ? (JSON.parse(raw) as JoinedSession) : null;
    } catch {
      return null;
    }
  });

  const handleJoined = useCallback((s: JoinedSession) => {
    try {
      window.sessionStorage.setItem('ir_active_session', JSON.stringify(s));
    } catch {
      // ignore storage errors
    }
    setSession(s);
    setInviteToken(null);
  }, []);

  if (inviteToken) {
    return <JoinScreen token={inviteToken} onJoined={handleJoined} />;
  }

  if (session) {
    return <ActiveRoom session={session} />;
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
