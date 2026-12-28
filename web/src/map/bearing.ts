export interface LatLon {
  lat: number;
  lon: number;
}

export interface BearingResult {
  distanceM: number;
  bearingDeg: number;
  cardinal: string;
}

const CARDINALS = ['N', 'NE', 'E', 'SE', 'S', 'SW', 'W', 'NW'] as const;

/**
 * Computes great-circle distance (meters) and initial bearing (degrees clockwise from north)
 * for staging points (§6.11).
 */
export function distanceAndBearing(from: LatLon, to: LatLon): BearingResult {
  const rad = Math.PI / 180;
  const earthR = 6_371_000;

  const dLat = (to.lat - from.lat) * rad;
  const dLon = (to.lon - from.lon) * rad;
  const lat1 = from.lat * rad;
  const lat2 = to.lat * rad;

  const a =
    Math.sin(dLat / 2) ** 2 +
    Math.cos(lat1) * Math.cos(lat2) * Math.sin(dLon / 2) ** 2;
  const distanceM = Math.round(2 * earthR * Math.atan2(Math.sqrt(a), Math.sqrt(1 - a)));

  const y = Math.sin(dLon) * Math.cos(lat2);
  const x = Math.cos(lat1) * Math.sin(lat2) - Math.sin(lat1) * Math.cos(lat2) * Math.cos(dLon);
  const bearingDeg = ((Math.atan2(y, x) * 180) / Math.PI + 360) % 360;
  const cardinalIdx = Math.round(bearingDeg / 45) % 8;

  return {
    distanceM,
    bearingDeg: Math.round(bearingDeg),
    cardinal: CARDINALS[cardinalIdx] ?? 'N',
  };
}
