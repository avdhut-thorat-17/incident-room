# Incident Room

Live incident response room for the FlytBase hiring assignment.

Outsiders join a per-incident browser room by link or QR in seconds (no accounts), share one honest live picture (participants, drones, video, zones, messages), work across weak/offline networks, and leave behind a hash-chained, tamper-evident record.

> **Disclaimer:** Supplements radio and agency command systems. It is not a safety-certified system.

## Quickstart (one-command demo)

Prerequisites: Docker Desktop, Go `1.26.8+`, Node `22+` / `24`.

```sh
cp .env.example .env   # adjust POSTGRES_PORT if 5432 is already in use
make demo
```

This starts PostGIS, LiveKit, and Caddy; applies `goose` migrations; builds `bin/api`, `bin/sim`, and `bin/bots`; seeds a `"Warehouse A Fire (Demo)"` incident with role invite links; starts the simulator console on `:8090`; and launches 4 field crew bots (one stationary, one silent).

- Web UI: `http://localhost:5173`
- API health / readiness / metrics: `http://localhost:8080/{healthz,readyz,metrics}`
- Simulator console: `http://localhost:8090`

## Checks & Tests

```sh
make check   # go vet, eslint, Go unit + PostGIS testcontainers, Vitest, builds
```

Latest verified bundle & suite metrics (Phase 10, `phase/10-submission`):
- Go packages: all 14 packages in `server/` + `sim/scenario` passing (real PostGIS integration tests via testcontainers)
- Frontend tests: 25 test files, 71 tests passing (`vitest`)
- Join screen bundle: `dist/assets/index-*.js` = **67.22 kB gzipped** (budget `< 100 kB`; MapLibre lazy-loaded in `IncidentMap-*.js`)
- PWA service worker: generated (`dist/sw.js`, `/api/` excluded from fallback)

## Documentation

- [Architecture](docs/ARCHITECTURE.md)
- [Architecture Decisions (ADR)](docs/DECISIONS.md)
- [Known Limitations](docs/LIMITATIONS.md)
- [Demo Walkthrough](docs/DEMO.md)
- [Implementation Guide](docs/IMPLEMENTATION_GUIDE.md)
- [Product Requirements](docs/REQUIREMENTS.md)
- [Network Fault Testing (Toxiproxy)](e2e/toxiproxy/README.md)
- [Load Testing (k6)](e2e/k6/README.md)

## Repository Layout

- `server/` — Go (`chi`, `pgx`, `sqlc`, `goose`, `coder/websocket`, `orb`, LiveKit SDK)
- `web/` — React 19, TypeScript strict, Vite 8, Tailwind 4, Zustand, MapLibre GL JS, PMTiles, `vite-plugin-pwa`, `idb`
- `sim/` — Separate Go module (`sim/cmd/sim`, `sim/cmd/bots`) with zero `server/` imports
- `site/` — Named GeoJSON site layer (`site.geojson`) and PMTiles directory
- `testdata/` — Shared cross-language `freshness.json` fixtures
- `e2e/` — Toxiproxy TCP fault harness and k6 fan-out benchmark
- `deploy/` — Local & production Docker Compose, Caddyfile, LiveKit configs
- `scripts/` — `seed.sh`, `demo.sh`, `deploy-vm.sh`, `fetch-tiles.sh`, `prepare-video.sh`
