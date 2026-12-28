# Architecture

Incident Room is organized around one core rule: **never render live information without showing its freshness state**, backed by a single append-only, hash-chained event log per incident.

## Components

- **API Server (`server/`)**: Go HTTP + WebSocket service (`chi/v5`, `pgx/v5`, `sqlc`, `goose`).
  - `access` — opaque SHA-256-hashed invite tokens (`#fragment`), session cookies (`ir_s_<incidentId>`), role matrix (`owner`, `operator`, `responder`, `observer`), `Origin` CSRF checks, per-endpoint rate limiters.
  - `eventlog` — transactional `SELECT ... FOR UPDATE` serialized appends, gapless `seq`, idempotency by `(incident_id, actor_id, client_msg_id)`, SHA-256 hash chain, single `CanSee` visibility predicate, and `Verify`.
  - `realtime` — one dispatcher goroutine per active incident, durable queue (cap 1024; overflow closes with `4008`), ephemeral latest-wins map, `netprofile` low-bandwidth throttling (`0.2 Hz` for telemetry/positions; durable events never shed).
  - `freshness` — pure Go & TS state evaluator verified against shared `testdata/freshness.json` fixtures.
  - `incident` — status/duration, silent & stationary alerts, ordered close/revoke sequence with bounded retry hooks.
  - `mapping` — versioned map features (`superseded_at`), `orb/planar` no-go geofencing with 2-fix confirmation, staging & sectors.
  - `drone` — `drone-sim/1` WebSocket ingest, free-form per-field telemetry descriptors, camera footprint geometry, warnings.
  - `media` — LiveKit explicit room creation (`auto_create: false`), 10-minute least-privilege tokens, `LocalBlobStore`, MIME sniffing (SVG/HTML rejected), `nosniff`, `CanSee` gated downloads.
  - `comms` — groups, messages with frozen audience at send time, receipts (`delivered`, `seen`, `acked`), roll calls, drone requests.
  - `review` — closed-only timeline (dual timestamps >5 s), replay with `viewAs` (`CanSee` + `delivery_cursors`), live rule-based catch-up, handover, `html/template`-escaped report export, chain verification.
  - `obs` — zero-dependency Prometheus `/metrics` endpoint.
- **Web App (`web/`)**: React 19 + TS strict + Vite 8 + Tailwind 4 PWA.
  - Join screen loads first (`~67 kB` gzipped); MapLibre GL JS is lazy-loaded.
  - IndexedDB (`idb`) stores disconnected snapshots, FIFO idempotent outbox, and media upload queue (text before media; thumbnail-only in low mode).
  - `bye closed|removed|revoked` wipes cached incident data locally.
- **Simulator (`sim/`)**: Independent Go module (zero `server/` imports) driving two drones with distinct telemetry field sets, YAML fire scenario, `:8090` fault console, looping H.264 video publishing, and 4 field crew bots.

## Two-Lane Realtime Model

1. **Durable lane (`event`)**: persisted in `events`, replayed after `lastSeq`, never silently dropped.
2. **Ephemeral lane (`state`)**: latest-wins positions, presence, and drone telemetry; throttled to `0.2 Hz` in `low` bandwidth mode.

## Security Boundaries

- Every API query is scoped by `incident_id` derived from the verified session cookie.
- Invite tokens travel in the URL fragment (`/j#<token>`) so they never hit server logs or `Referer` headers.
- Strict CSP, `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`, and HTTPS HSTS headers.
- Rate limits protect `/join` (20/min), `/messages` (60/min), and `/media` uploads (20/min).
- Post-close HTML exports use Go's `html/template` auto-escaping plus `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'`.

## Scale Path (Documented, Not Built)

For multi-instance deployment:
- Swap the in-memory `realtime.Bus` for a Valkey pub/sub notification bus.
- Move `LocalBlobStore` to S3-compatible object storage.
- Enable incident-sticky routing at the reverse proxy.
- Monthly range-partition `telemetry` and `positions`.
