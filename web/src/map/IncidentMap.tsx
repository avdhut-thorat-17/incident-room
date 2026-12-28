import { useEffect, useRef, useState } from 'react';
import {
  Map as MapLibreMap,
  Marker,
  NavigationControl,
  addProtocol,
  type GeoJSONSource,
  type GeoJSONSourceSpecification,
  type MapMouseEvent,
  type StyleSpecification,
} from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import { Protocol } from 'pmtiles';
import siteGeoJsonRaw from '../../../site/site.geojson?raw';
import { formatAge, type Fresh } from '../freshness/freshness';
import { accuracyCirclePolygon } from './geo';

const siteGeoJson = JSON.parse(siteGeoJsonRaw) as GeoJSONSourceSpecification['data'];

export const SITE_CENTER: [number, number] = [73.6944, 18.5613];

function freshWord(f: Fresh): string {
  switch (f) {
    case 'live':
      return 'Live';
    case 'delayed':
      return 'Delayed';
    case 'stale':
      return 'Stale';
    case 'disconnected':
      return 'Disconnected';
    case 'unavailable':
      return 'Unavailable';
  }
}

let pmtilesRegistered = false;

function ensurePMTilesProtocol(): void {
  if (pmtilesRegistered) return;
  const protocol = new Protocol();
  addProtocol('pmtiles', protocol.tile);
  pmtilesRegistered = true;
}

function buildBaseStyle(): StyleSpecification {
  const pmtilesUrl = import.meta.env.VITE_PMTILES_URL as string | undefined;
  const sources: StyleSpecification['sources'] = {};
  const layers: StyleSpecification['layers'] = [
    {
      id: 'background',
      type: 'background',
      paint: { 'background-color': '#111318' },
    },
  ];

  if (pmtilesUrl) {
    sources.protomaps = {
      type: 'vector',
      url: `pmtiles://${pmtilesUrl}`,
      attribution: '© OpenStreetMap contributors',
    };
    layers.push(
      {
        id: 'pm-water',
        type: 'fill',
        source: 'protomaps',
        'source-layer': 'water',
        paint: { 'fill-color': '#172536' },
      },
      {
        id: 'pm-roads',
        type: 'line',
        source: 'protomaps',
        'source-layer': 'roads',
        paint: { 'line-color': '#2c3240', 'line-width': 1.2 },
      },
      {
        id: 'pm-buildings',
        type: 'fill',
        source: 'protomaps',
        'source-layer': 'buildings',
        paint: { 'fill-color': '#1d222b' },
      },
    );
  }

  return {
    version: 8,
    sources,
    layers,
  };
}

export interface SiteSelection {
  id: string;
  name: string;
  kind: string;
  note?: string;
}

export interface ParticipantMarkerData {
  id: string;
  callsign: string;
  displayName: string;
  lat: number;
  lon: number;
  accuracyM?: number;
  headingDeg?: number;
  source: 'gps' | 'manual';
  fresh: Fresh;
  ageMs: number | null;
  hidden?: boolean;
}

export interface DroneMarkerData {
  id: string;
  name: string;
  lat: number;
  lon: number;
  headingDeg?: number;
  fresh: Fresh;
  ageMs: number | null;
}

export interface IncidentMapProps {
  participants?: ParticipantMarkerData[];
  drones?: DroneMarkerData[];
  incidentArea?: GeoJSONSourceSpecification['data'] | null;
  onSelectPoint?: (lngLat: { lon: number; lat: number }) => void;
  highlightedSiteId?: string | null;
}

function buildMarkerElement(p: ParticipantMarkerData): HTMLDivElement {
  const wrap = document.createElement('div');
  wrap.className = 'flex flex-col items-center select-none';
  wrap.setAttribute('data-fresh', p.fresh);
  wrap.setAttribute('aria-label', `person ${p.displayName}, ${freshWord(p.fresh)}`);

  const badge = document.createElement('div');
  const staleOrLost = p.fresh === 'stale' || p.fresh === 'disconnected';
  const delayed = p.fresh === 'delayed';

  badge.className = staleOrLost
    ? 'flex h-8 min-w-8 items-center justify-center rounded-full border-2 border-dashed border-neutral-400 bg-transparent px-1.5 font-mono text-xs font-bold text-neutral-300'
    : delayed
      ? 'flex h-8 min-w-8 items-center justify-center rounded-full border-2 border-amber-400 bg-amber-950 px-1.5 font-mono text-xs font-bold text-amber-200'
      : 'flex h-8 min-w-8 items-center justify-center rounded-full border-2 border-emerald-400 bg-emerald-950 px-1.5 font-mono text-xs font-bold text-emerald-100';
  // Use textContent only — never innerHTML with user/sim text (§9.1).
  badge.textContent = p.callsign;
  wrap.appendChild(badge);

  if (typeof p.headingDeg === 'number' && !staleOrLost) {
    const arrow = document.createElement('div');
    arrow.className = 'text-[10px] leading-none text-emerald-300';
    arrow.style.transform = `rotate(${p.headingDeg}deg)`;
    arrow.textContent = '▲';
    wrap.insertBefore(arrow, badge);
  }

  const label = document.createElement('div');
  label.className = 'mt-0.5 whitespace-nowrap rounded bg-neutral-950/90 px-1 text-[10px] text-neutral-200';
  const parts: string[] = [];
  if (p.source === 'manual') parts.push('manual');
  if (p.hidden) parts.push('BG');
  if (p.ageMs !== null) parts.push(formatAge(p.ageMs));
  label.textContent = parts.length > 0 ? `${p.displayName} · ${parts.join(' · ')}` : p.displayName;
  wrap.appendChild(label);

  return wrap;
}

function buildDroneMarkerElement(d: DroneMarkerData): HTMLDivElement {
  const wrap = document.createElement('div');
  wrap.className = 'flex flex-col items-center select-none';
  wrap.setAttribute('data-fresh', d.fresh);
  wrap.setAttribute('aria-label', `drone ${d.name}, ${freshWord(d.fresh)}`);

  const staleOrLost = d.fresh === 'stale' || d.fresh === 'disconnected';
  const badge = document.createElement('div');
  badge.className = staleOrLost
    ? 'flex h-8 w-8 items-center justify-center rounded-md border-2 border-dashed border-neutral-400 bg-neutral-950/80 font-mono text-[10px] font-bold text-neutral-300'
    : d.fresh === 'delayed'
      ? 'flex h-8 w-8 items-center justify-center rounded-md border-2 border-amber-400 bg-amber-950 font-mono text-[10px] font-bold text-amber-200'
      : 'flex h-8 w-8 items-center justify-center rounded-md border-2 border-sky-400 bg-sky-950 font-mono text-[10px] font-bold text-sky-100';
  badge.textContent = 'DRN';
  if (typeof d.headingDeg === 'number' && !staleOrLost) {
    badge.style.transform = `rotate(${d.headingDeg}deg)`;
  }
  wrap.appendChild(badge);

  const label = document.createElement('div');
  label.className = 'mt-0.5 whitespace-nowrap rounded bg-neutral-950/90 px-1 text-[10px] text-sky-100';
  label.textContent = d.ageMs !== null ? `${d.name} · ${formatAge(d.ageMs)}` : d.name;
  wrap.appendChild(label);
  return wrap;
}

export function IncidentMap({
  participants = [],
  drones = [],
  incidentArea = null,
  onSelectPoint,
  highlightedSiteId,
}: IncidentMapProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const mapRef = useRef<MapLibreMap | null>(null);
  const markersRef = useRef<Record<string, Marker>>({});
  const droneMarkersRef = useRef<Record<string, Marker>>({});
  const onSelectRef = useRef(onSelectPoint);
  const [selected, setSelected] = useState<SiteSelection | null>(null);
  const [mapLoaded, setMapLoaded] = useState(false);

  useEffect(() => {
    onSelectRef.current = onSelectPoint;
  }, [onSelectPoint]);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    ensurePMTilesProtocol();

    const map = new MapLibreMap({
      container: el,
      style: buildBaseStyle(),
      center: SITE_CENTER,
      zoom: 16.5,
      attributionControl: { compact: true },
    });
    mapRef.current = map;
    // Exposed strictly for testing oracle map unproject (§2.5, §4.2).
    (window as unknown as { __map?: MapLibreMap }).__map = map;

    map.addControl(new NavigationControl({ showCompass: true }), 'top-right');

    map.on('load', () => {
      map.addSource('site', {
        type: 'geojson',
        data: siteGeoJson,
      });

      map.addSource('incident-area', {
        type: 'geojson',
        data: { type: 'FeatureCollection', features: [] },
      });

      map.addSource('accuracy-circles', {
        type: 'geojson',
        data: { type: 'FeatureCollection', features: [] },
      });

      map.addLayer({
        id: 'incident-area-fill',
        type: 'fill',
        source: 'incident-area',
        paint: { 'fill-color': '#ef4444', 'fill-opacity': 0.14 },
      });

      map.addLayer({
        id: 'incident-area-outline',
        type: 'line',
        source: 'incident-area',
        paint: { 'line-color': '#ef4444', 'line-width': 2.5 },
      });

      map.addLayer({
        id: 'site-buildings',
        type: 'fill',
        source: 'site',
        filter: ['in', ['get', 'kind'], ['literal', ['building', 'tank']]],
        paint: {
          'fill-color': [
            'case',
            ['==', ['get', 'kind'], 'tank'],
            '#3b4754',
            '#2a303c',
          ],
          'fill-opacity': 0.9,
        },
      });

      map.addLayer({
        id: 'site-buildings-outline',
        type: 'line',
        source: 'site',
        filter: ['in', ['get', 'kind'], ['literal', ['building', 'tank']]],
        paint: {
          'line-color': '#9ca3af',
          'line-width': 1.5,
        },
      });

      map.addLayer({
        id: 'site-roads',
        type: 'line',
        source: 'site',
        filter: ['==', ['get', 'kind'], 'road'],
        paint: {
          'line-color': '#64748b',
          'line-width': 4,
          'line-dasharray': [2, 1],
        },
      });

      map.addLayer({
        id: 'accuracy-circles-fill',
        type: 'fill',
        source: 'accuracy-circles',
        paint: {
          'fill-color': [
            'case',
            ['==', ['get', 'fresh'], 'live'],
            '#10b981',
            ['==', ['get', 'fresh'], 'delayed'],
            '#f59e0b',
            '#9ca3af',
          ],
          'fill-opacity': 0.15,
        },
      });

      map.addLayer({
        id: 'accuracy-circles-outline',
        type: 'line',
        source: 'accuracy-circles',
        paint: {
          'line-color': [
            'case',
            ['==', ['get', 'fresh'], 'live'],
            '#10b981',
            ['==', ['get', 'fresh'], 'delayed'],
            '#f59e0b',
            '#9ca3af',
          ],
          'line-width': 1,
          'line-dasharray': [2, 2],
        },
      });

      map.addLayer({
        id: 'site-points',
        type: 'circle',
        source: 'site',
        filter: ['in', ['get', 'kind'], ['literal', ['gate', 'hydrant']]],
        paint: {
          'circle-radius': 6,
          'circle-color': [
            'case',
            ['==', ['get', 'kind'], 'hydrant'],
            '#38bdf8',
            '#f59e0b',
          ],
          'circle-stroke-color': '#09090b',
          'circle-stroke-width': 2,
        },
      });

      map.addLayer({
        id: 'site-labels',
        type: 'symbol',
        source: 'site',
        layout: {
          'text-field': ['get', 'name'],
          'text-size': 12,
          'text-offset': [0, 1.1],
          'text-anchor': 'top',
          'text-allow-overlap': true,
        },
        paint: {
          'text-color': '#f3f4f6',
          'text-halo-color': '#09090b',
          'text-halo-width': 1.5,
        },
      });

      map.on('click', (e: MapMouseEvent) => {
        const hits = map.queryRenderedFeatures(e.point, {
          layers: ['site-buildings', 'site-points'],
        });
        const top = hits[0];
        if (top?.properties && !onSelectRef.current) {
          const props = top.properties as Record<string, unknown>;
          setSelected({
            id: String(props.id ?? ''),
            name: String(props.name ?? 'Site feature'),
            kind: String(props.kind ?? ''),
            note: typeof props.hazardNote === 'string'
              ? props.hazardNote
              : typeof props.contents === 'string'
                ? props.contents
                : undefined,
          });
          return;
        }
        if (onSelectRef.current) {
          onSelectRef.current({ lon: e.lngLat.lng, lat: e.lngLat.lat });
          return;
        }
        setSelected(null);
      });

      setMapLoaded(true);
    });

    const markers = markersRef.current;
    const droneMarkers = droneMarkersRef.current;
    return () => {
      Object.values(markers).forEach((m) => m.remove());
      Object.values(droneMarkers).forEach((m) => m.remove());
      markersRef.current = {};
      droneMarkersRef.current = {};
      delete (window as unknown as { __map?: MapLibreMap }).__map;
      map.remove();
      mapRef.current = null;
      setMapLoaded(false);
    };
  }, []);

  // Update highlighted site outline.
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !mapLoaded || !map.getLayer('site-buildings-outline')) return;
    map.setPaintProperty('site-buildings-outline', 'line-color', [
      'case',
      ['==', ['get', 'id'], highlightedSiteId ?? ''],
      '#fbbf24',
      '#9ca3af',
    ]);
    map.setPaintProperty('site-buildings-outline', 'line-width', [
      'case',
      ['==', ['get', 'id'], highlightedSiteId ?? ''],
      3.5,
      1.5,
    ]);
  }, [highlightedSiteId, mapLoaded]);

  // Update incident area polygon source.
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !mapLoaded) return;
    const src = map.getSource('incident-area') as GeoJSONSource | undefined;
    if (!src) return;
    src.setData(incidentArea ?? { type: 'FeatureCollection', features: [] });
  }, [incidentArea, mapLoaded]);

  // Update participant markers & accuracy circles with honest freshness visuals.
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !mapLoaded) return;

    const currentMarkers = markersRef.current;
    const nextIds = new Set(participants.map((p) => p.id));

    for (const [id, marker] of Object.entries(currentMarkers)) {
      if (!nextIds.has(id)) {
        marker.remove();
        delete currentMarkers[id];
      }
    }

    const circleFeatures = participants
      .filter((p) => typeof p.accuracyM === 'number' && p.accuracyM > 0)
      .map((p) => ({
        type: 'Feature' as const,
        properties: { id: p.id, fresh: p.fresh },
        geometry: accuracyCirclePolygon(p.lat, p.lon, p.accuracyM!),
      }));

    const circleSrc = map.getSource('accuracy-circles') as GeoJSONSource | undefined;
    circleSrc?.setData({
      type: 'FeatureCollection',
      features: circleFeatures,
    });

    for (const p of participants) {
      currentMarkers[p.id]?.remove();
      const el = buildMarkerElement(p);
      currentMarkers[p.id] = new Marker({ element: el, anchor: 'center' })
        .setLngLat([p.lon, p.lat])
        .addTo(map);
    }
  }, [participants, mapLoaded]);

  // Update center-anchored drone markers with exact §2.5 aria-label contract.
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !mapLoaded) return;

    const current = droneMarkersRef.current;
    const nextIds = new Set(drones.map((d) => d.id));
    for (const [id, marker] of Object.entries(current)) {
      if (!nextIds.has(id)) {
        marker.remove();
        delete current[id];
      }
    }
    for (const d of drones) {
      current[d.id]?.remove();
      const el = buildDroneMarkerElement(d);
      current[d.id] = new Marker({ element: el, anchor: 'center' })
        .setLngLat([d.lon, d.lat])
        .addTo(map);
    }
  }, [drones, mapLoaded]);

  return (
    <div className="relative h-full w-full overflow-hidden rounded-xl border border-neutral-800 bg-neutral-950">
      <div ref={containerRef} className="h-full w-full" aria-label="Incident map" />
      {selected && (
        <div
          role="status"
          className="absolute right-3 bottom-3 left-3 flex items-center justify-between gap-2 rounded-lg border border-amber-500/60 bg-neutral-900/95 px-3 py-2 text-sm text-neutral-100 shadow-lg"
        >
          <div className="min-w-0">
            <span className="font-semibold">{selected.name}</span>
            <span className="ml-2 text-xs text-neutral-400 uppercase">{selected.kind}</span>
            {selected.note && <p className="text-xs text-amber-200">{selected.note}</p>}
          </div>
          <button
            type="button"
            onClick={() => setSelected(null)}
            className="min-h-8 rounded border border-neutral-700 px-2 text-xs text-neutral-300"
          >
            Close
          </button>
        </div>
      )}
    </div>
  );
}

export default IncidentMap;
