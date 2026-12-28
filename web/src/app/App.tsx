import { useState } from 'react';
import { JoinScreen, type JoinedSession } from '../features/access/JoinScreen';

function readInitialInviteToken(): string | null {
  if (typeof window === 'undefined') return null;
  if (!window.location.pathname.startsWith('/j')) return null;
  const hash = window.location.hash.replace(/^#/, '').trim();
  if (!hash) return null;
  // Clear the token from the address bar immediately after reading it into memory.
  window.history.replaceState(null, '', window.location.pathname);
  return hash;
}

export function App() {
  const [inviteToken] = useState<string | null>(() => readInitialInviteToken());
  const [session, setSession] = useState<JoinedSession | null>(null);

  if (session) {
    return (
      <main className="flex min-h-dvh flex-col justify-center bg-neutral-950 px-6 text-neutral-100">
        <div className="mx-auto w-full max-w-md rounded-xl border border-neutral-800 bg-neutral-900 p-6">
          <p className="text-xs font-medium tracking-wider text-amber-400 uppercase">
            {session.incident.status}
          </p>
          <h1 className="mt-1 text-2xl font-semibold">{session.incident.title}</h1>
          <p className="mt-2 text-sm text-neutral-300">
            Joined as <span className="font-semibold text-neutral-100">{session.participant.displayName}</span>{' '}
            ({session.participant.org} · <span className="font-mono">{session.participant.callsign}</span>)
          </p>
          <p className="mt-4 text-xs text-neutral-400">
            Live map and event stream connect in Phase 2–3.
          </p>
        </div>
      </main>
    );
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
