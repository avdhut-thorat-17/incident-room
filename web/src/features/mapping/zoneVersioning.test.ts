import { describe, expect, it } from 'vitest';
import { activeSupersededOutlines, buildZoneChangeNotice, type MapFeatureDTO } from './zoneVersioning';

describe('zoneVersioning', () => {
  it('shows superseded outlines only inside the 60s window', () => {
    const now = Date.parse('2026-12-28T12:01:00Z');
    const recent: MapFeatureDTO = {
      id: 'z1',
      version: 1,
      kind: 'no_go',
      callsign: 'Z1',
      label: 'North Tank Line',
      geom: { type: 'Polygon', coordinates: [] },
      supersededAt: '2026-12-28T12:00:30Z',
    };
    const old: MapFeatureDTO = {
      ...recent,
      version: 0,
      supersededAt: '2026-12-28T11:59:50Z',
    };

    const visible = activeSupersededOutlines([recent, old], now);
    expect(visible.map((f) => f.version)).toEqual([1]);
    expect(buildZoneChangeNotice('Z1', 'North Tank Line', 2)).toBe('Z1 changed · North Tank Line (now v2)');
  });
});
