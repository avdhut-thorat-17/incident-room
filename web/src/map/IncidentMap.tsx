import { useEffect, useRef, useState } from 'react';
import {
  Map as MapLibreMap,
  NavigationControl,
  addProtocol,
  type GeoJSONSourceSpecification,
  type MapMouseEvent,
  type StyleSpecification,
} from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import { Protocol } from 'pmtiles';
import siteGeoJsonRaw from '../../../site/site.geojson?raw';

const siteGeoJson = JSON.parse(siteGeoJsonRaw) as GeoJSONSourceSpecification['data'];

export const SITE_CENTER: [number, number] = [73.8567, 18.52075];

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

export interface IncidentMapProps {
  onSelectPoint?: (lngLat: { lon: number; lat: number }) => void;
  highlightedSiteId?: string | null;
  children?: React.ReactNode;
}

export function IncidentMap({ onSelectPoint, highlightedSiteId }: IncidentMapProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const mapRef = useRef<MapLibreMap | null>(null);
  const [selected, setSelected] = useState<SiteSelection | null>(null);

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

    map.addControl(new NavigationControl({ showCompass: true }), 'top-right');

    map.on('load', () => {
      map.addSource('site', {
        type: 'geojson',
        data: siteGeoJson,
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
        if (top?.properties) {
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
        setSelected(null);
        onSelectPoint?.({ lon: e.lngLat.lng, lat: e.lngLat.lat });
      });
    });

    return () => {
      map.remove();
      mapRef.current = null;
    };
  }, [onSelectPoint]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map || !map.getLayer('site-buildings-outline')) return;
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
  }, [highlightedSiteId]);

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
