# Incident Room — Design Document

**Avdhut Thorat · FlytBase Hiring Assignment · 29 Dec 2026**

## 1. How I Structured the Build & Directed Agents

I worked through small, gated steps with one conventional commit per step rather than one big prompt:

- **Incremental gates:** Product first (`v0`–`v1.0`), then testing gates (`g1` starter-kit bridge, `g2` standalone harness and oracles, `g3` planted-bug matrix, `g4` explorer and replay).
- **Order of checks vs. bugs:** The *first* Playwright suite and oracles were committed before planting `b01`–`b08`. After auditing the tester, I strengthened it (adding the offline-viewer stall test, `ffmpeg` clip references, the 3 fps stutter check, and 3-sample confirmation) and *then* had a fresh agent with no access to `testing/` plant blind holdouts `h01` and `h02`.
- **Corrections I made along the way (full log in `docs/AGENT_LOG.md`):**
  1. *Pivoting to the starter kit:* My early AI-drafted plan missed the existing simulator, so initial phases built a standalone Go simulator and LiveKit pipeline. After reading the kit's source, I replaced that path with a thin Node `bridge/` on its socket stream and reused its `whep.ts` player.
  2. *Building a real user-level harness:* Early phases stopped at unit and integration tests. Re-reading the assignment made clear that Part 2 needs end-to-end testing of the running app with switchable bugs and reproducible evidence.
  3. *Healthy-run bug fixes:* Running the suite live caught **5 product/config defects and 1 test-harness bug** (logged in `AGENT_LOG.md`), plus a `ws.onopen` freshness reset caught later by `viewer-offline.spec.ts`.
  4. *Laptop-sleep clock drift:* After overnight sleep, the kit container clock lagged ~83 min (`ageMs: 5013551`), causing the bridge to flag every frame stale until restart—concrete proof of why source-time freshness matters.

## 2. Product Architecture & Main Simplifications

Incident Room lets responders join a shared live incident map by link without creating an account. Its core rule is **never display live information without its freshness state**.

- **Go API (`server/`):** `chi/v5`, `pgx/v5`, `sqlc`, `goose`, PostGIS 17. Every query scopes by `incident_id` from the verified `HttpOnly` cookie. Durable writes go through `eventlog.Append` (gapless `seq`, `Idempotency-Key`, SHA-256 hash chain). One visibility rule (`eventlog.CanSee`) gates live fan-out, reload, media, and replay.
- **Two-lane realtime hub:** One dispatcher goroutine per incident. Durable events buffer up to 1024 (overflow closes with `4008` so clients catch up by `lastSeq`). Ephemeral updates (positions, presence, telemetry) keep latest-wins state and throttle to `0.2 Hz` in low-bandwidth mode.
- **Starter-kit bridge (`bridge/`):** Node service (`socket.io-client`) with manual reconnect forwarding `drone-sim/1` frames to `/api/v1/ingest`. Handles the kit's three freshness traps: source-time `ageMs`, dropping older jittered readings, and keeping timestamp-less `battery`/`attitude`/`flight_status` stale until a heartbeat `< 3 s` arrives.
- **React 19 PWA (`web/`):** Strict TypeScript, Tailwind 4, Zustand, lazy-loaded MapLibre GL JS (join chunk `71.6 kB` gzipped), IndexedDB cache wiped on close/removal. Site layer sits at `18.5613, 73.6944`. Reuses kit `whep.ts`; marks `< 10 fps` over 3 s as `Delayed` (3 fps `video-stutter`) and `> 5 s` without frames as `Stale`.
- **Main simplifications:** Name+org join via `#fragment` invite token (no SSO; token stays out of logs); single-instance in-memory bus (Valkey scale path documented); localhost + `390×844` mobile viewports instead of VM deploy; unauthenticated kit MediaMTX WHEP (URL stays reachable after close); `sim/` and LiveKit retained for reference.

## 3. Testing System Architecture & What "Correct" Means

**Principle:** *Agents explore, deterministic code judges.* `testing/` imports zero product code and never reads `BUG`, product source, or `/api/v1/client-flags`.

**What "correct" means:** Rules `I1`–`I11` translate the assignment requirements into checkable promises—stale data never reads `Live`, private messages never leak, markers match drone truth, and closed sessions stop serving data. The specific time and distance cutoffs (`telemetry live 3 s`, `video stale 5 s`, `delivery 5 s`, `grace 2 s`, `30 m` marker tolerance) are my own engineering choices stored in `testing/expectations.yaml`:

- **I1** Age > threshold + grace is never labelled `Live` · **I2** Frozen/stopped video is never `Live` · **I3** Selected drone's video matches its clip · **I4** Rendered marker sits within `30 m` of truth (`unproject`) · **I5** Shared item delivered once within cutoff · **I6** Private message absent from unentitled screen, WS, and HTTP reload · **I7** Rejected/unconfirmed send never reads `Sent` · **I8** One join creates one participant row · **I9** Closed incident rejects old session (`401`/`403`) · **I10** Closed report preserves exact author and order · **I11** Zero uncaught page errors or unexpected `5xx`.

- **Three independent truths:** (1) Starter kit `GET :4000/api/control/state`; (2) `ffmpeg` reference clips (`testing/refs/1.gray..4.gray`, 150 frames @ 5 fps, `32×18` luminance Pearson correlation, majority vote, skipping blank keyframes with `variance <= 1`, pairwise max cross-clip corr `0.75–0.91` across all 6 clip pairs); and (3) chronological action ledger (`{time, actor, action, args}`).
- **Faults & confirmation:** `resetWorld()` resets the kit before scenarios and throws `INCONCLUSIVE` if unreachable. `controlLink()` queues downstream WS frames during silent TCP stalls and flushes on resume (`viewer-offline.spec.ts`); `route.fetch()` + `route.abort('connectionreset')` injects lost ACKs after commit. `ConfirmTracker(3)` debounces violations across 3 samples (`500 ms` apart) in `faults.spec.ts`.

## 4. Test Levels & Coverage

| Level | Covered & Executed Live (11 Playwright Tests, Real Chrome) | Not Yet Covered / Gaps |
|---|---|---|
| **L1** | Functional UI (**I7**), E2E join→message→ack→close→review, Responsive `390×844` (`elementFromPoint` occlusion) | **Usability** (cognitive load / wording review); **Visual UI** (automated screenshot overlap / layout judge) |
| **L2** | API vs. screen, Map/geospatial (**I4**), Video (**I2** freeze/drop, **I3** `ffmpeg` clip refs, `video-stutter` 3 fps, `join_to_picture_ms` on localhost), Telemetry (**I1** source-time age) | Responder GPS local-aging check (missed `h02`); `battery`, geofence, and jitter specs |
| **L3** | Multi-user realtime (**I5**, **I8**), Reload persistence (**I6**), Network recovery (`lost-ack`, `viewer-offline`, `sim-offline`, `video-freeze`), Accessibility (`@axe-core/playwright`), Security (**I6**, **I9**), Audit (**I10**), Runtime health (**I11**) | Mid-session participant removal WS check (missed `h01`); 10-min / 20-reconnect soak test; live k6 100-socket run |

## 5. Planted Bugs, Blind Holdouts & Results

Each row ran the **entire 11-test suite** against a fresh `bin/api` with only `BUG` set (unset for Playwright; `run-matrix.sh` rejects an already-busy `:8080`). **Healthy runs: 10/10 passed** with zero false alarms (`83–167 s`, mean `103.5 s`). **Join-to-picture (measured on localhost):** `1.36–3.40 s`, median `2.15 s`, mean `2.22 s`.

- `b01` false "Sent" (L1) → `lost-ack` (**I7**, 95 s) · `b02` phone overlay (L1) → `responsive-a11y` (88 s) · `b03` wrong marker slot (L2) → `drone-switch`+`kit-smoke` (**I4**, 98 s) · `b04` label-only drone switch (L2) → `drone-switch` (**I3**, 94 s; **5/5 repeats caught** matching `drone-1` under `Drone 2`) · `b05` `ageMs=0` replay (L2) → `faults` (**I1**, 91 s) · `b06` fresh `Idempotency-Key` (L3) → `lost-ack` (**I5**, 102 s) · `b07` `GET /messages` skips `CanSee` (L3) → `private` (**I6**, 92 s) · `b08` wrong report author (L3) → `close` (**I10**, 101 s).
- **Overall recall:** All **8 of 8** scripted bugs were caught across one full-suite run each. Because I authored both the rules and those eight faults, an unseen pair is a more honest measure—and on two blind holdouts planted by a separate agent with no access to `testing/`, the suite caught **0 of 2**:
  - `h01` (MISSED, 167 s): `RemoveParticipant` revokes DB sessions/HTTP, but skips `onDisconnect(..., "removed")`, leaving the removed user's open WebSocket live (no `bye`/`4003`).
  - `h02` (MISSED, 124 s): responder GPS markers omit local aging after updates stop, staying green at `Live · 0 s`.

## 6. Limits & Bugs I Found in My Own Harness

1. **Timing-fragile drone-switch check (`b04`):** My first check only compared two live frames at `> 0.96`, which depended on timing and could miss swapped clips (e.g., Drone 2 showing Drone 3). Installing `ffmpeg`, saving `refs/1.gray..4.gray`, switching to majority-vote `identifyClip`, and skipping blank keyframes (`variance > 1`) fixed this; `b04` failed **5/5** repeats cleanly.
2. **Conditional assertions (`faults.spec.ts`):** Guarding checks with `if (frozen)` and `if (d1Marker)` risked passing silently. Removing those guards exposed that `video-freeze` removes the MediaMTX path and the player switches to `Video disconnected` in ~4 s. Checks now assert `frozen || streamDropped` and test 3 fps `video-stutter`.
3. **Stale API process guard:** A leftover `bin/api` PID silently served healthy responses during the first `b04` 5× attempt; `run-matrix.sh` now aborts if `:8080` is busy or `API_PID` exits early.

## 7. Explorer Run, Cost & Flakiness Control

- **Explorer (`testing/explorer/`):** Drives all 4 actors from compact ARIA snapshots using `gemini-2.5-flash` (plain `fetch`) with an OpenAI-compatible fallback and a `$0` heuristic walker when no key is set. Findings replay twice without an LLM before reporting. With `GEMINI_API_KEY` unset, the executed run used the `heuristic` walker (`deterministic-adversarial-v1`): **20 steps, 0 LLM tokens ($0.00), 0 findings, 0 false alarms**.
- **Cost & flakiness:** Core 11-test suite uses **0 tokens ($0.00)** and passed **10/10** with `--retries=0`. `workers: 1` prevents shared starter-kit fault collisions; `ConfirmTracker(3)` debounces transient spikes with `2 s` grace; `resetWorld()` isolates infra faults as `INCONCLUSIVE`.

## 8. Tools & Models Used

Go 1.26, `chi/v5`, `pgx/v5`, `sqlc`, `goose`, PostGIS 17, `coder/websocket`, React 19, TypeScript 6, Vite 8, Tailwind 4, Zustand, MapLibre GL JS, IndexedDB, Node 23, `socket.io-client`, FlytBase starter kit (MediaMTX, `whep.ts`), Playwright (host Google Chrome), `@axe-core/playwright`, `ffmpeg`, `yaml`. **Agents/models:** Antigravity IDE coding agent for phased implementation and a separate blind-holdout subagent; explorer configured for `gemini-2.5-flash` over plain `fetch` (with OpenAI-compatible fallback and `$0` heuristic walker) plus `replay.ts` for 2× no-LLM confirmation.

## 9. Next Two Weeks

1. Leave `h01` and `h02` recorded as blind misses here; next, add participant-removal WS teardown and responder-GPS aging checks, fix both flags, and run a fresh blind holdout pair.
2. Run `explorer/run.ts` with a real `GEMINI_API_KEY` and record tokens, findings, and false alarms. Add `battery`, geofence, and jittered-timestamp scenarios.
3. Run the 10-min / 20-reconnect soak test and live k6 100-socket fan-out; proxy WHEP video behind session auth so closed incidents revoke stream access; spike a Valkey bus for multi-instance failover.
