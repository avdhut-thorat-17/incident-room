export type Fresh = 'live' | 'delayed' | 'stale' | 'disconnected' | 'unavailable';
export type FreshSource = 'viewer_link' | 'position' | 'telemetry' | 'video';

const RANK: Record<Exclude<Fresh, 'unavailable'>, number> = {
  live: 0,
  delayed: 1,
  stale: 2,
  disconnected: 3,
};

export function evaluate(source: FreshSource, ageMs: number | null, linkLost: boolean): Fresh {
  if (ageMs === null) {
    return linkLost ? 'disconnected' : 'unavailable';
  }
  if (linkLost) {
    return 'disconnected';
  }
  const age = Math.max(0, ageMs);

  switch (source) {
    case 'viewer_link':
      if (age <= 5_000) return 'live';
      if (age <= 10_000) return 'delayed';
      return 'disconnected';
    case 'position':
      if (age <= 15_000) return 'live';
      if (age <= 45_000) return 'delayed';
      return 'stale';
    case 'telemetry':
      if (age <= 3_000) return 'live';
      if (age <= 10_000) return 'delayed';
      return 'stale';
    case 'video':
      if (age <= 1_500) return 'live';
      if (age <= 5_000) return 'delayed';
      return 'stale';
  }
}

// Effective state shown = worse of the source and the viewer's own link (§6.4).
export function effective(source: Fresh, viewerLink: Fresh): Fresh {
  if (source === 'unavailable') return 'unavailable';
  if (viewerLink === 'unavailable') return source;
  return RANK[source] >= RANK[viewerLink] ? source : viewerLink;
}

export function formatAge(ageMs: number | null): string {
  if (ageMs === null) return '';
  const totalSec = Math.max(0, Math.floor(ageMs / 1000));
  if (totalSec < 60) return `${totalSec} s`;
  const mins = Math.floor(totalSec / 60);
  const secs = totalSec % 60;
  return secs === 0 ? `${mins} m` : `${mins} m ${secs} s`;
}
