# Incident Room — Design Document (FlytBase Hiring Assignment)

**Author:** Avdhut Thorat · **Date:** 29 Dec 2026 · **Repo:** `github.com/avdhut-thorat-17/incident-room` (private)

> **Page 1 of 2**

## 1. How I Structured the Build & Directed Agents

I broke the build into small, gated phases with strict rules instead of handing over the whole problem in one prompt:

- **One branch and one conventional commit per step**, with tests and builds green before committing.
- **Explicit phase gates:** stopped at every gate (`v0`–`v1.0` for the product, then `g1`–`g4` for the starter-kit bridge and testing system) to verify what was built before moving on.
- **Checks committed strictly before bugs:** git history records oracles (`86fbe32`, `ecb7aae`, `be68ef1`), core invariants (`906e15c`), and all Level 1–3 Playwright scenarios (`9f28f94`) *before* any bug flag (`b01`–`b08`) was added.
- **Key agent corrections I made (logged in `docs/AGENT_LOG.md`):**
  1. **Wrong simulator assumption:** My initial `IMPLEMENTATION_GUIDE.md` assumed there was no simulator, so the agents built a custom Go simulator and LiveKit publishing. After re-reading the assignment PDF and starter-kit source, I pivoted to a small Node bridge (`bridge/`) forwarding the kit's `socket.io` topics and reused its `whep.ts` video player.
  2. **Missing Part 2 testing system:** Initial phases treated unit and integration tests as done. Re-reading the PDF showed Part 2 requires testing the *running product* from the user's point of view with reproducible evidence and planted bugs.
  3. **Dependency hygiene:** Caught `ws@8.23.4` and `@playwright/test@1.66.1` published inside a 14-day stability window; pinned `ws@8.23.2` and `@playwright/test@1.65.2`.
  4. **6 real defects caught on the healthy build** once Playwright ran live (e.g., `GET /api/v1/ingest` blocked with `403` by browser `Origin` middleware; `App.tsx` not refreshing participants on WS `participant.joined`; WCAG AA `color-contrast` failure on primary buttons; Vite proxy `ALLOWED_ORIGINS` missing `:5173`).

## 2. Product Architecture & Main Simplifications

Incident Room is a shared live response room built around one rule: **never display live information without its freshness state**.

- **Go API (`server/`):** `chi/v5`, `pgx/v5`, `sqlc`, `goose`, PostGIS. Every query is scoped by `incident_id` derived from the verified `HttpOnly` session cookie. All durable changes flow through `eventlog.Append` (row-locked gapless `seq`, `Idempotency-Key`, SHA-256 hash chain) and a single `eventlog.CanSee` visibility predicate shared across live delivery, message reload, media, and review replay.
- **Two-lane realtime hub (`server/internal/realtime`):** one dispatcher goroutine per incident. Durable events use a bounded queue (overflow closes with `4008` so the client resumes by `lastSeq`—never silently dropped). Ephemeral state (positions, presence, drone telemetry) uses latest-wins maps and throttles to `0.2 Hz` in low-bandwidth mode.
- **Starter-kit bridge (`bridge/`):** connects `socket.io-client@4.8.4` to `localhost:4000` (`auth: {"org-id":"flytbase"}`) with manual reconnect after server kick or refused handshake, then forwards `drone-sim/1` frames to `/api/v1/ingest`. Handles all three kit freshness traps: source-time `ageMs` (never arrival time), dropping older jittered timestamps, and marking timestamp-less `battery`/`attitude`/`flight_status` stale until a heartbeat `< 3 s` arrives.
- **React 19 + TS strict PWA (`web/`):** lazy-loads MapLibre GL JS (join chunk `71.5 kB` gzipped), moves `site.geojson` to `18.5613, 73.6944`, plays the kit's MediaMTX WHEP streams via `whep.ts`, and marks `< 10 fps` over 3 s as `Delayed` (`video-stutter` runs at 3 fps) and `> 5 s` without frames as `Stale`.
- **Main simplifications:** name-and-org join via `#fragment` invite token (no accounts/SSO; token stays out of server logs/`Referer`); single-instance in-memory dispatcher (documented Valkey scale path); localhost + `390×844` mobile viewport testing instead of VM deployment; unauthenticated kit MediaMTX video (saved WHEP URL remains reachable after close—recorded limitation); `sim/` and LiveKit retained from v1.0 for reference.

---

> **Page 2 of 2**

## 3. Testing System Architecture & Correctness Oracles

**Core principle:** *Agents explore, deterministic code judges.* The `testing/` package is completely standalone—zero imports from product code, and it **never** reads `BUG`, product source, or `/api/v1/client-flags`.

```
[Actors: owner, firefighter (390×844), police, lateJoiner] ──actions──► [Running Product + Starter Kit]
              │                                                                     │
       [Action Ledger]                                                [DOM/ARIA Observe + WS/HTTP]
              └──────────────► [Invariant Engine I1–I11] ◄── [Kit /api/control/state + Video Oracle]
                                       │
                              [HTML/JSON Report + Traces]   ◄── [Explorer (Gemini) + 2× No-LLM Replay]
```

- **Three independent sources of truth:** (1) Starter kit `GET :4000/api/control/state` (immune to socket faults), (2) Live video fingerprint (`32×18` luminance normalized Pearson correlation, majority vote, `> 5 s` freeze detector), and (3) Action ledger (`{time, actor, action, args}`).
- **Map oracle:** reads where center-anchored markers *actually render on screen* using `window.__map.unproject`, checked against truth samples from the last `3 s` within `30 m`.
- **Per-actor fault injection:** `page.routeWebSocket` queues frames during silent TCP stalls and flushes on resume (never drops live TCP frames); `route.fetch()` + `route.abort('connectionreset')` simulates lost HTTP ACKs after server commit.
- **Blind Explorer Agent (`testing/explorer/`):** uses ARIA snapshots + **Google Gemini `gemini-2.5-flash` free tier** (plain `fetch`, with OpenAI-compatible and `$0` heuristic fallbacks). Every violation is saved as `actions.json` and **replayed twice with no LLM**; reported only if it reproduces both times.

## 4. Test Levels, Categories & Honest Coverage

| Level | Covered (Executed Live) | Not Yet Covered / Deferred |
|---|---|---|
| **L1** | Functional UI (I7), End-to-end join→message→ack→close→review, Responsive `390×844` (`elementFromPoint` occlusion) | Automated screenshot overlap/visual judge agent |
| **L2** | API vs. screen, Map & geospatial (I4 `unproject`), Video & media (I2 freeze, I3 clip switch), Telemetry (I1 source-time age) | Precomputed `ffmpeg` clip-ID refs (`ffmpeg` not installed locally; `drone-switch` compares live frames cross-drone) |
| **L3** | Multi-user realtime (I5, I8), State/reload persistence (I6), Network/recovery (`lost-ack`, `sim-offline`, `video-freeze`), Accessibility (`@axe-core/playwright`), Security/permissions (I6, I9), Audit/history (I10), Runtime health (I11) | 10-min/20-reconnect soak test; live k6 100-socket run (in-process 100-sub test passes); `video-stutter` 3 fps live scenario |

## 5. Planted Bugs & Verified Live Matrix (`docs/BUG_MATRIX.md`)

Each row ran the **entire 9-test Playwright suite** against `bin/api` with only `BUG` set (unset for Playwright).

| Mode | Bug (Level) | Verdict | Caught By | Time |
|---|---|---|---|---|
| `healthy` (×3) | None (3 consecutive runs) | **HEALTHY** | none (9/9 passed: `57s`, `55s`, `58s`) | ~57 s |
| `b01` | Shows "Sent" before server accepts (L1) | **CAUGHT** | `lost-ack.spec.ts` (I7) | 70 s |
| `b02` | Phone overlay covers `Acknowledge` (L1) | **CAUGHT** | `responsive-a11y.spec.ts` (`elementFromPoint`) | 60 s |
| `b03` | Drone marker shifted / wrong slot (L2) | **CAUGHT** | `drone-switch.spec.ts` + `kit-smoke.spec.ts` (I4) | 57 s |
| `b04` | Switch drones updates label, keeps Drone 1 video (L2) | **CAUGHT** | `drone-switch.spec.ts` (I3) | 48 s |
| `b05` | Replayed telemetry stamped `ageMs = 0` (L2) | **CAUGHT** | `faults.spec.ts` (I1) | 51 s |
| `b06` | Retry generates new `Idempotency-Key` (L3) | **CAUGHT** | `lost-ack.spec.ts` (I5) | 50 s |
| `b07` | `GET /messages` skips `CanSee` on reload (L3) | **CAUGHT** | `private.spec.ts` (I6) | 50 s |
| `b08` | Closed report names wrong author (L3) | **CAUGHT** | `close.spec.ts` (I10) | 49 s |

## 6. Cost, Flakiness, Tools & Next Two Weeks

- **Cost & flakiness:** Core 9-test suite uses **0 LLM tokens ($0.00)** and runs in ~57 s (`workers: 1` avoids global fault collisions; `retries: 1` flags pass-on-rerun as flaky rather than hiding it). `ConfirmTracker` debounces violations across 3 consecutive 500 ms samples with 2 s grace. Explorer caps at 20–40 steps on Gemini's free tier and confirms via 2× no-LLM replay.
- **Tools & models:** Go 1.26, React 19, TypeScript 6, Vite 8, Tailwind 4, MapLibre GL, PostGIS 17, Docker Compose, Node 23, `socket.io-client`, FlytBase starter kit (`whep.ts`, MediaMTX), Playwright 1.65 (`channel: 'chrome'`), `@axe-core/playwright`, Antigravity coding agent, Gemini `gemini-2.5-flash` (explorer config).
- **Next two weeks:** (1) Run a **blind holdout bug session** (`h01`/`h02`) in a fresh agent context with zero `testing/` access; (2) install `ffmpeg` to generate static `refs/*.gray` clip fingerprints and add a live `video-stutter` 3 fps + `battery` + `zone` scenario; (3) run a 10-minute/20-reconnect soak test and live k6 100-socket fan-out run; (4) add authenticated video proxying so WHEP URLs revoke on incident close, and run a multi-instance Valkey bus spike.
