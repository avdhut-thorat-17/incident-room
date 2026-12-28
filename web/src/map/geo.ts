export interface AccuracyPolygon {
  type: 'Polygon';
  coordinates: [number, number][][];
}

const METERS_PER_DEG_LAT = 111_320;

/**
 * Generates an approximate flat-ground accuracy circle polygon around (lat, lon) in meters.
 */
export function accuracyCirclePolygon(
  lat: number,
  lon: number,
  radiusM: number,
  steps = 24,
): AccuracyPolygon {
  const r = Math.max(1, radiusM);
  const cosLat = Math.max(0.01, Math.cos((lat * Math.PI) / 180));
  const ring: [number, number][] = [];

  for (let i = 0; i <= steps; i++) {
    const angle = (i / steps) * 2 * Math.PI;
    const dNorth = r * Math.cos(angle);
    const dEast = r * Math.sin(angle);
    ring.push([
      lon + dEast / (METERS_PER_DEG_LAT * cosLat),
      lat + dNorth / METERS_PER_DEG_LAT,
    ]);
  }
  return { type: 'Polygon', coordinates: [ring] };
}
