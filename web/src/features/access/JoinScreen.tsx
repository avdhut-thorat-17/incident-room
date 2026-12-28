import { useState, type FormEvent } from 'react';

export interface JoinedSession {
  incident: {
    id: string;
    title: string;
    kind: string;
    siteId: string;
    status: string;
    startedAt: string;
  };
  participant: {
    id: string;
    displayName: string;
    org: string;
    role: string;
    callsign: string;
    joinedAt: string;
  };
  rejoined: boolean;
}

interface JoinScreenProps {
  token: string;
  onJoined: (session: JoinedSession) => void;
}

export function JoinScreen({ token, onJoined }: JoinScreenProps) {
  const [name, setName] = useState('');
  const [org, setOrg] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    const trimmedName = name.trim();
    const trimmedOrg = org.trim();
    if (!trimmedName || !trimmedOrg) {
      setError('Enter both your name and organisation.');
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const res = await fetch('/api/v1/join', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin',
        body: JSON.stringify({
          token,
          name: trimmedName,
          org: trimmedOrg,
        }),
      });
      const data = (await res.json()) as JoinedSession & {
        error?: { code: string; message: string };
      };
      if (!res.ok) {
        setError(data.error?.message ?? 'Could not join incident.');
        return;
      }
      onJoined(data);
    } catch {
      setError('Network error. Check your signal and try again.');
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <main className="flex min-h-dvh flex-col justify-center bg-neutral-950 px-5 py-8 text-neutral-100">
      <div className="mx-auto w-full max-w-sm">
        <h1 className="text-2xl font-semibold tracking-tight">Join Incident Room</h1>
        <p className="mt-2 text-sm text-neutral-300">
          No account needed. Access is limited to this incident while it is active.
        </p>

        <form onSubmit={handleSubmit} className="mt-6 space-y-4">
          <div>
            <label htmlFor="join-name" className="block text-sm font-medium text-neutral-200">
              Your name
            </label>
            <input
              id="join-name"
              type="text"
              required
              maxLength={80}
              autoComplete="name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g. Priya Rao"
              className="mt-1.5 min-h-12 w-full rounded-lg border border-neutral-700 bg-neutral-900 px-3.5 text-base text-neutral-100 placeholder:text-neutral-500 focus:border-amber-400 focus:outline-none"
            />
          </div>

          <div>
            <label htmlFor="join-org" className="block text-sm font-medium text-neutral-200">
              Organisation
            </label>
            <input
              id="join-org"
              type="text"
              required
              maxLength={80}
              autoComplete="organization"
              value={org}
              onChange={(e) => setOrg(e.target.value)}
              placeholder="e.g. Fire, Police, Medical, Gas Utility"
              className="mt-1.5 min-h-12 w-full rounded-lg border border-neutral-700 bg-neutral-900 px-3.5 text-base text-neutral-100 placeholder:text-neutral-500 focus:border-amber-400 focus:outline-none"
            />
          </div>

          {error && (
            <p role="alert" className="rounded-lg border border-red-700 bg-red-950/60 px-3.5 py-2.5 text-sm text-red-200">
              {error}
            </p>
          )}

          <button
            type="submit"
            disabled={submitting}
            className="min-h-14 w-full rounded-lg bg-amber-500 px-4 text-base font-semibold text-neutral-950 active:bg-amber-400 disabled:opacity-60"
          >
            {submitting ? 'Joining…' : 'Join incident'}
          </button>
        </form>

        <p className="mt-6 text-xs text-neutral-400">
          Supplements radio and agency command systems. Not a safety-certified system.
        </p>
      </div>
    </main>
  );
}
