import { useState, type ChangeEvent } from 'react';
import { resizePhotoWithThumb } from '../media/imageResize';

const CATEGORIES = [
  { id: 'hazard', label: 'Hazard', icon: '⚠' },
  { id: 'person', label: 'Person', icon: '●' },
  { id: 'poi', label: 'Fire / Smoke', icon: '▲' },
  { id: 'water', label: 'Rising water', icon: '≈' },
] as const;

interface FieldReportSheetProps {
  incidentId: string;
  location: { lat: number; lon: number } | null;
  onReported?: (callsign: string, label: string) => void;
  onClose?: () => void;
}

/**
 * One-tap mobile-first field report sheet (§6.8, §8).
 * Always posts the map marker FIRST so place & text never wait for media upload.
 */
export function FieldReportSheet({ incidentId, location, onReported, onClose }: FieldReportSheetProps) {
  const [category, setCategory] = useState<(typeof CATEGORIES)[number]['id']>('hazard');
  const [note, setNote] = useState('');
  const [photo, setPhoto] = useState<File | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleFile = (e: ChangeEvent<HTMLInputElement>) => {
    setPhoto(e.target.files?.[0] ?? null);
  };

  const submit = async () => {
    if (!location) {
      setError('Location unavailable. Share GPS or tap "I am here" first.');
      return;
    }
    const catMeta = CATEGORIES.find((c) => c.id === category) ?? CATEGORIES[0];
    const kind = category === 'water' ? 'hazard' : category;
    const label = note.trim() || catMeta.label;
    const clientMsgId = `rep-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;

    setSubmitting(true);
    setError(null);
    try {
      // Step 1: Post marker immediately (never waits for media upload!).
      const res = await fetch(`/api/v1/incidents/${incidentId}/features`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin',
        body: JSON.stringify({
          kind,
          label,
          status: 'reported',
          clientMsgId,
          geom: { type: 'Point', coordinates: [location.lon, location.lat] },
        }),
      });
      if (!res.ok) {
        setError('Could not save report. Check connection.');
        return;
      }
      const data = (await res.json()) as { feature?: { callsign: string; label: string } };
      onReported?.(data.feature?.callsign ?? 'H?', data.feature?.label ?? label);

      // Step 2: Upload resized EXIF-stripped photo in background if attached.
      if (photo) {
        void resizePhotoWithThumb(photo)
          .then(({ full }) => {
            const fd = new FormData();
            fd.append('kind', 'photo');
            fd.append('lat', String(location.lat));
            fd.append('lon', String(location.lon));
            fd.append('file', full, `report-${Date.now()}.jpg`);
            return fetch(`/api/v1/incidents/${incidentId}/media`, {
              method: 'POST',
              credentials: 'same-origin',
              body: fd,
            });
          })
          .catch(() => {
            // Best-effort; marker is already recorded on the map.
          });
      }
      onClose?.();
    } catch {
      setError('Network error. Report was not sent.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <section
      aria-label="Field report"
      className="rounded-xl border border-neutral-700 bg-neutral-900 p-4 text-neutral-100 shadow-xl"
    >
      <div className="flex items-center justify-between">
        <h2 className="text-base font-semibold">Quick report</h2>
        {onClose && (
          <button
            type="button"
            onClick={onClose}
            className="min-h-10 rounded-lg border border-neutral-700 px-3 text-xs text-neutral-300"
          >
            Cancel
          </button>
        )}
      </div>

      <div className="mt-3 grid grid-cols-2 gap-2">
        {CATEGORIES.map((c) => (
          <button
            key={c.id}
            type="button"
            onClick={() => setCategory(c.id)}
            className={`min-h-14 rounded-lg border px-3 text-left text-sm font-semibold ${
              category === c.id
                ? 'border-amber-400 bg-amber-500/20 text-amber-100'
                : 'border-neutral-700 bg-neutral-800 text-neutral-200'
            }`}
          >
            <span aria-hidden="true" className="mr-1.5">{c.icon}</span>
            {c.label}
          </button>
        ))}
      </div>

      <input
        type="text"
        value={note}
        onChange={(e) => setNote(e.target.value)}
        placeholder="Short note (optional, e.g. gas cylinder venting)"
        maxLength={140}
        className="mt-3 min-h-12 w-full rounded-lg border border-neutral-700 bg-neutral-950 px-3 text-sm text-neutral-100 placeholder:text-neutral-500"
      />

      <label className="mt-3 flex min-h-12 cursor-pointer items-center justify-between rounded-lg border border-dashed border-neutral-600 px-3 text-xs text-neutral-300">
        <span>{photo ? `Photo attached: ${photo.name}` : 'Attach photo (optional, EXIF stripped)'}</span>
        <input type="file" accept="image/*" capture="environment" onChange={handleFile} className="hidden" />
      </label>

      {error && (
        <p role="alert" className="mt-2 rounded border border-red-700 bg-red-950/60 px-3 py-2 text-xs text-red-200">
          {error}
        </p>
      )}

      <button
        type="button"
        disabled={submitting}
        onClick={() => void submit()}
        className="mt-3 min-h-14 w-full rounded-lg bg-amber-500 text-base font-semibold text-neutral-950 active:bg-amber-400 disabled:opacity-60"
      >
        {submitting ? 'Sending…' : 'Send report'}
      </button>
    </section>
  );
}
