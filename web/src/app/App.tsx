import { useEffect, useState } from 'react';
import { JoinScreen, type JoinedSession } from '../features/access/JoinScreen';
import { IncidentHeader } from '../features/incident/IncidentHeader';
import { PresenceList, type PresenceMember } from '../features/presence/PresenceList';
import { ViewerLinkBanner } from '../freshness/ViewerLinkBanner';
import { evaluate } from '../freshness/freshness';
import { RealtimeClient } from '../realtime/client';
import { useRealtimeStore } from '../realtime/store';

function readInitialInviteToken(): string | null {
  if (typeof window === 'undefined') return null;
  if (!window.location.pathname.startsWith('/j')) return null;
  const hash = window.location.hash.replace(/^#/, '').trim();
  if (!hash) return null;
  // Clear the token from the address bar immediately after reading it into memory.
  window.history.replaceState(null, '', window.location.pathname);
  return hash;
}

function ActiveRoom({ session }: { session: JoinedSession }) {
  const connected = useRealtimeStore((s) => s.connected);
  const lastServerFrameAt = useRealtimeStore((s) => s.lastServerFrameAt);
  const ephemeral = useRealtimeStore((s) => s.ephemeral);
  const events = useRealtimeStore((s) => s.events);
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
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const client = new RealtimeClient({ incidentId: session.incident.id });
    client.start();

    let cancelled = false;
    void fetch(`/api/v1/incidents/${session.incident.id}/snapshot`, { credentials: 'same-origin' })
      .then((res) => (res.ok ? res.json() : null))
      .then((data: { incident?: { status: string }; participants?: PresenceMember[] } | null) => {
        if (cancelled || !data) return;
        if (data.incident?.status) setStatus(data.incident.status);
        if (Array.isArray(data.participants)) setMembers(data.participants);
      })
      .catch(() => {
        // Offline / retry handled by realtime client.
      });

    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => {
      cancelled = true;
      clearInterval(timer);
      client.stop();
    };
  }, [session.incident.id]);

  // Apply live incident status updates from durable events.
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

  return (
    <div className="flex min-h-dvh flex-col bg-neutral-950 text-neutral-100">
      <IncidentHeader
        title={session.incident.title}
        status={displayedStatus}
        startedAt={session.incident.startedAt}
      />
      <ViewerLinkBanner />
      <main className="mx-auto flex w-full max-w-2xl flex-1 flex-col gap-4 p-4">
        <section>
          <h2 className="mb-2 text-xs font-semibold tracking-wider text-neutral-400 uppercase">
            Participants ({enrichedMembers.length})
          </h2>
          <PresenceList members={enrichedMembers} viewerLink={viewerLink} />
        </section>
      </main>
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
