import type { Page } from '@playwright/test';

export interface LatLon {
  lat: number;
  lon: number;
}

export interface TruthPositionSample extends LatLon {
  time: number;
}

const EARTH_RADIUS_M = 6_371_000;

export function haversineMeters(a: LatLon, b: LatLon): number {
  const toRad = (deg: number) => (deg * Math.PI) / 180;
  const dLat = toRad(b.lat - a.lat);
  const dLon = toRad(b.lon - a.lon);
  const lat1 = toRad(a.lat);
  const lat2 = toRad(b.lat);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(lat1) * Math.cos(lat2) * Math.sin(dLon / 2) ** 2;
  return 2 * EARTH_RADIUS_M * Math.asin(Math.min(1, Math.sqrt(h)));
}

/**
 * Checks whether an on-screen marker coordinate is within toleranceMeters
 * of ANY truth sample recorded in the last windowMs (default 3 s, §3.2).
 */
export function checkMarkerAgainstTruth(
  marker: LatLon,
  truthSamples: readonly TruthPositionSample[],
  nowMs: number,
  toleranceMeters = 30,
  windowMs = 3_000,
): { ok: boolean; minDistanceM: number } {
  const recent = truthSamples.filter((s) => nowMs - s.time <= windowMs && s.time <= nowMs + 500);
  if (recent.length === 0) {
    return { ok: false, minDistanceM: Number.POSITIVE_INFINITY };
  }
  let minDist = Number.POSITIVE_INFINITY;
  for (const s of recent) {
    const d = haversineMeters(marker, s);
    if (d < minDist) minDist = d;
  }
  return { ok: minDist <= toleranceMeters, minDistanceM: minDist };
}

/**
 * Reads where a center-anchored marker ACTUALLY sits on screen via window.__map.unproject (§4.2).
 */
export async function readMarkerLatLon(page: Page, ariaLabelPrefix: string): Promise<LatLon | null> {
  return page.evaluate((prefix) => {
    const el = document.querySelector(`[aria-label^="${prefix},"]`);
    const map = (window as unknown as {
      __map?: {
        getContainer: () => HTMLElement;
        unproject: (pt: [number, number]) => { lat: number; lng: number };
      };
    }).__map;
    if (!el || !map) return null;
    const r = el.getBoundingClientRect();
    const c = map.getContainer().getBoundingClientRect();
    const p = map.unproject([r.x + r.width / 2 - c.x, r.y + r.height / 2 - c.y]);
    return { lat: p.lat, lon: p.lng };
  }, ariaLabelPrefix);
}
