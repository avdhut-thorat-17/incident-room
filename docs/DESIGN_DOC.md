# Incident Room — Design Document

**Avdhut Thorat · FlytBase Hiring Assignment · 29 Dec 2026**

## 1. How I Structured the Build & Directed Agents

I broke the assignment into gated phases with small commits instead of one large prompt:

- **Phase gates:** Product built incrementally (`v0`–`v1.0`), then testing gates (`g1` bridge, `g2` harness and oracles, `g3` bug matrix, `g4` explorer). Each gate had to pass checks before moving on.
- **Checks strictly before bugs:** Oracles, invariants, and all Level 1–3 Playwright specs were committed *before* any bug flag (`b01`–`b08`) was added. Blind holdouts (`h01`, `h02`) were later planted by a fresh agent with no access to `testing/`.
- **Corrections I made to agents (logged in `docs/AGENT_LOG.md`):**
  1. **Wrong simulator assumption:** The initial AI-drafted plan (`IMPLEMENTATION_GUIDE.md`) assumed no external simulator, so agents built a custom Go simulator and LiveKit publishing. After re-reading the assignment PDF and starter-kit source, I pivoted to a small Node `bridge/` subscribing to the kit's `socket.io` topics and reusing its `whep.ts` player.
  2. **Missing Part 2 testing system:** Early phases treated unit and integration tests as complete. Re-reading the PDF clarified that Part 2 requires testing the *running product* from a user's viewpoint with reproducible evidence and switchable bugs.
  3. **Real defects caught on healthy runs:** 5 product/config defects (`403` on `/join` behind Vite proxy; `POST /invites` response key mismatch; `403` on non-browser Bearer `GET /api/v1/ingest`; missing WS `participant.joined` member refresh freezing the DM dropdown; WCAG AA button `color-contrast` via axe) and 1 test-harness bug (duplicate `context.tracing.start()`). Tightening `viewer-offline.spec.ts` also caught `ws.onopen` prematurely setting `lastServerFrameAt` to `Live · 0 s` before any server frame arrived.
  4. **Overnight clock drift:** After laptop sleep, the starter-kit container clock drifted ~83 min (`ageMs: 5013551`), causing the bridge to honestly mark every frame stale until container restart—real evidence for source-time freshness.

## 2. Product Architecture & Main Simplifications

Incident Room lets responders join a per-incident live map by link with no account. Core rule: **never display live information without showing its freshness state**.

- **Go API (`server/`):** `chi/v5`, `pgx/v5`, `sqlc`, `goose`, PostGIS 17. Every query scopes by `incident_id` from the verified `HttpOnly` session cookie. Durable changes flow through `eventlog.Append` (row-locked gapless `seq`, `Idempotency-Key`, SHA-256 hash chain). One predicate—`eventlog.CanSee`—gates live delivery, reload, media, and replay.
- **Two-lane realtime hub:** One dispatcher goroutine per incident. Durable events queue up to 1024 (overflow closes with `4008` so clients resume by `lastSeq`). Ephemeral state (positions, presence, drone telemetry) uses latest-wins maps and throttles to `0.2 Hz` in low-bandwidth mode.
- **Starter-kit bridge (`bridge/`):** Connects `socket.io-client` to `localhost:4000` with manual reconnect and forwards `drone-sim/1` frames to `/api/v1/ingest`. Handles all three kit freshness traps: source-time `ageMs`, dropping older jittered readings, and keeping timestamp-less `battery`/`attitude`/`flight_status` stale until a heartbeat `< 3 s` arrives.
- **React 19 PWA (`web/`):** Strict TypeScript, Tailwind 4, Zustand, lazy-loaded MapLibre GL JS (join chunk `71.6 kB` gzipped), IndexedDB offline cache wiped on close/removal. Site layer moved to `18.5613, 73.6944`. Reuses kit `whep.ts`; marks `< 10 fps` over 3 s as `Delayed` (`video-stutter` runs at 3 fps) and `> 5 s` without frames as `Stale`.
- **Main simplifications:** Name+org join via `#fragment` invite token (no accounts/SSO; token stays out of logs/`Referer`); single-instance in-memory dispatcher (documented Valkey scale path); localhost + `390×844` mobile viewports instead of VM deployment; unauthenticated kit MediaMTX WHEP (URL remains reachable after close); `sim/` and LiveKit kept from v1.0 for reference.

## 3. Testing System Architecture & Correctness Oracles

**Principle:** *Agents explore, deterministic code judges.* `testing/` imports zero product code and **never** reads `BUG`, product source, or `/api/v1/client-flags`.

- **Actors & isolation:** Playwright drives Chrome across `owner`, `firefighter` (`390×844`), `police`, and `lateJoiner`. `resetWorld()` resets the starter kit before each scenario and throws `INCONCLUSIVE` on unreachable preconditions so infra faults aren't blamed on the product.
- **Three independent truths:** (1) Starter kit `GET :4000/api/control/state`; (2) `ffmpeg` reference clips (`testing/refs/1.gray..4.gray`, 150 frames @ 5 fps, `32×18` luminance Pearson correlation, majority vote, skipping blank keyframes with `variance <= 1`, cross-clip max corr `0.773–0.886`); and (3) action ledger (`{time, actor, action, args}`).
- **Map & link oracles:** `window.__map.unproject` checks rendered marker centers within `30 m` of truth from the last `3 s`. `controlLink()` uses `page.routeWebSocket` to queue downstream frames during silent TCP stalls and flush on resume (`viewer-offline.spec.ts`). `route.fetch()` + `route.abort('connectionreset')` simulates lost HTTP ACKs after server commit.
- **Confirmation & evidence:** `ConfirmTracker` debounces violations across 3 consecutive 500 ms samples (`faults.spec.ts`) with `2 s` grace. Every failure keeps Playwright trace, screenshots, and repro steps.
- **Explorer (`testing/explorer/`):** Uses compact ARIA snapshots across all 4 actors, Gemini `gemini-2.5-flash` free tier when `GEMINI_API_KEY` is set, and deterministic heuristic fallback otherwise. Findings replay **twice without an LLM** and are reported only if reproduced.

## 4. Test Levels & Categories

| Level | Covered & Executed Live | Not Yet Covered |
|---|---|---|
| **L1** | Functional UI (I7), E2E join→message→ack→close→review, Responsive `390×844` (`elementFromPoint` occlusion) | Advisory screenshot overlap judge |
| **L2** | API vs. screen, Map/geospatial (I4 `unproject`), Video (I2 freeze/drop, I3 `ffmpeg` clip refs, `video-stutter` 3 fps, `join_to_picture_ms`), Telemetry (I1 source-time age) | Responder GPS local-aging check (missed `h02`); `battery`/geofence/jitter specs |
| **L3** | Multi-user realtime (I5, I8), Reload persistence (I6), Network recovery (`lost-ack`, `viewer-offline` stall/flush, `sim-offline`, `video-freeze`), Accessibility (`@axe-core/playwright`), Security (I6, I9 close), Audit (I10), Runtime health (I11) | Mid-session participant removal WS check (missed `h01`); 10-min soak; live k6 100-socket run |

## 5. Results: Healthy Runs, Planted Bugs, Blind Holdouts & Explorer

- **10 consecutive healthy runs:** **10/10 HEALTHY**, zero false alarms (`83–167 s`, mean `103.5 s`). `join_to_picture_ms`: `1.36–3.40 s` (median `2.15 s`, mean `2.22 s`).
- **Planted bugs (`b01`–`b08`, full 11-test suite each):** **8 of 8 planted bugs caught, one run each.** The bugs and checks were designed together, so holdouts are the fairer test.
  - `b01` false "Sent" (L1) → `lost-ack` (I7, 95 s) · `b02` phone overlay (L1) → `responsive-a11y` (88 s) · `b03` wrong marker slot (L2) → `drone-switch`+`kit-smoke` (I4, 98 s) · `b04` label-only drone switch (L2) → `drone-switch` (I3, 94 s; **5/5 repeats caught** matching `drone-1` under `Drone 2`) · `b05` `ageMs=0` replay (L2) → `faults` (I1, 91 s) · `b06` new `Idempotency-Key` (L3) → `lost-ack` (I5, 102 s) · `b07` `GET /messages` skips `CanSee` (L3) → `private` (I6, 92 s) · `b08` wrong report author (L3) → `close` (I10, 101 s).
- **Blind holdouts (`h01`, `h02`, planted by a fresh agent with no `testing/` access):** **0 of 2 caught.**
  - `h01` (MISSED, 167 s): `RemoveParticipant` revokes DB sessions/HTTP, but skips closing the removed user's already-open WebSocket (`bye`/`4003`). No test removes a participant mid-session.
  - `h02` (MISSED, 124 s): responder GPS markers omit local aging after updates pause. `I1` checks drone telemetry under `sim-offline`, not responder GPS.
- **Explorer run (`GEMINI_API_KEY` unset):** ran `heuristic` fallback (`deterministic-adversarial-v1`), **20 steps**, **0 LLM tokens ($0.00)**, **0 findings**, **0 false alarms**. No keyed Gemini run was executed yet.

## 6. Where My Tester Was Weak

1. **Drone-switch correlation flaw (`b04`):** The first check only flagged if two live frames correlated above `0.96` (timing-dependent; could miss swapped streams). I installed `ffmpeg`, built `refs/1.gray..4.gray` (150 frames @ 5 fps), switched to majority-vote `identifyClip` with blank-keyframe skipping (`variance > 1`), and verified **5/5** caught.
2. **Silent `if` guards (`faults.spec.ts`):** `if (frozen)` and `if (d1Marker)` could pass having checked nothing. Removing them revealed that `video-freeze` drops the MediaMTX path and the app switches to `Video disconnected` in ~4 s. Updated preconditions now fail unless the stream actually freezes or drops (`frozen || streamDropped`), and added live `video-stutter` (3 fps).
3. **Blind holdout gaps (`h01`, `h02`) & stale API port:** A leftover `bin/api` PID silently served healthy responses during the first `b04` 5× attempt; `run-matrix.sh` now aborts if `:8080` is busy or `API_PID` exits early.

## 7. Cost, Flakiness, Tools & Next Two Weeks

- **Cost & flakiness:** Full 11-test suite uses **0 LLM tokens ($0.00)**, `workers: 1` prevents global fault collisions, `ConfirmTracker` debounces 3 samples, `retries: 0` in matrix (`retries: 1` configured for CI flake detection).
- **Tools & models:** Go 1.26, `chi/v5`, `pgx/v5`, `sqlc`, `goose`, PostGIS 17, React 19, TypeScript 6, Vite 8, Tailwind 4, MapLibre GL JS, Node 23, `socket.io-client`, FlytBase starter kit (`whep.ts`, MediaMTX), Playwright (Chrome), `@axe-core/playwright`, `ffmpeg`, Antigravity coding agent; Gemini `gemini-2.5-flash` configured for explorer.
- **Next two weeks:** (1) Close holdout gaps with mid-session participant removal WS tests (`h01`) and responder GPS local-aging tests (`h02`), then run a fresh holdout pair; (2) run the explorer with a real `GEMINI_API_KEY` and record tokens/findings/false alarms; (3) run a 10-min/20-reconnect soak test and live k6 100-socket fan-out; (4) proxy WHEP video behind session auth and test a Valkey bus for multi-instance failover.
