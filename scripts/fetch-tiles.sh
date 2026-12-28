#!/bin/sh
set -eu

# Fetches a self-hosted Protomaps PMTiles extract for the demo incident site bounding box.
# Requires the open-source `pmtiles` CLI: https://docs.protomaps.com/pmtiles/cli
# Output is written to site/tiles/site.pmtiles (gitignored).

OUT_DIR="$(cd "$(dirname "$0")/.." && pwd)/site/tiles"
OUT_FILE="$OUT_DIR/site.pmtiles"
SOURCE_URL="${PMTILES_SOURCE_URL:-}"
BBOX="${PMTILES_BBOX:-73.845,18.512,73.868,18.529}"
MAX_ZOOM="${PMTILES_MAX_ZOOM:-16}"

mkdir -p "$OUT_DIR"

if [ -z "$SOURCE_URL" ]; then
  echo "Usage: PMTILES_SOURCE_URL=https://build.protomaps.com/YYYYMMDD.pmtiles ./scripts/fetch-tiles.sh"
  echo "Defaults: PMTILES_BBOX=$BBOX PMTILES_MAX_ZOOM=$MAX_ZOOM"
  echo "Note: The map renders site.geojson cleanly offline even before site.pmtiles is fetched."
  exit 1
fi

if ! command -v pmtiles >/dev/null 2>&1; then
  echo "ERROR: 'pmtiles' CLI not found. Install from https://github.com/protomaps/go-pmtiles/releases" >&2
  exit 1
fi

pmtiles extract "$SOURCE_URL" "$OUT_FILE" --bbox="$BBOX" --maxzoom="$MAX_ZOOM"
echo "Saved $OUT_FILE (serve with Caddy/Vite and set VITE_PMTILES_URL=/tiles/site.pmtiles)."
