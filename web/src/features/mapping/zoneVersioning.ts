export interface MapFeatureDTO {
  id: string;
  version: number;
  kind: string;
  callsign: string;
  label: string;
  geom: {
    type: string;
    coordinates: unknown;
  };
  status?: string;
  assignedGroup?: string;
  supersededAt?: string;
}

export const SUPERSEDED_VISIBLE_MS = 60_000;

/**
 * Returns superseded zone outlines still inside the 60 s visibility window (§6.11)
 * so responders clearly see what changed without mistaking old boundaries for current.
 */
export function activeSupersededOutlines(
  superseded: MapFeatureDTO[],
  nowMs: number = Date.now(),
): MapFeatureDTO[] {
  return superseded.filter((f) => {
    if (!f.supersededAt) return false;
    const age = nowMs - Date.parse(f.supersededAt);
    return age >= 0 && age <= SUPERSEDED_VISIBLE_MS;
  });
}

export function buildZoneChangeNotice(callsign: string, label: string, version: number): string {
  return `${callsign} changed · ${label} (now v${version})`;
}
