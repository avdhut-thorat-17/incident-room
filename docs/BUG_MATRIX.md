# Live Bug Matrix Results (Commit `fa21ab1` — 13-Test Suite)

Executed on `2026-12-29` against commit `fa21ab1` with the live **FlytBase starter kit** (`:4000/:8889`), Node **bridge** (`:8091`), **Incident Room Go API** (`:8080`), **Vite web app** (`:5173`), and **Google Chrome** (`channel: 'chrome'`).

Every row ran the **entire 13-test Playwright suite** (`testing/run-matrix.sh`, `--retries=0`) with `BUG` passed **only** to `bin/api` and unset before launching Playwright. `run-matrix.sh` rejects an already-busy port `8080` and aborts if `bin/api` exits early. `testing/` never reads `BUG`, product source, or `/api/v1/client-flags`.

## Healthy Runs (10 Consecutive on `fa21ab1`)

| Run | Verdict | Failed Tests | Duration | `join_to_picture_ms` (localhost) |
|---|---|---|---|---|
| 1 | HEALTHY | none | 128 s | 1325 |
| 2 | HEALTHY | none | 122 s | 1614 |
| 3 | HEALTHY | none | 124 s | 1329 |
| 4 | HEALTHY | none | 120 s | 1387 |
| 5 | HEALTHY | none | 123 s | 1632 |
| 6 | HEALTHY | none | 137 s | 3405 |
| 7 | HEALTHY | none | 127 s | 1146 |
| 8 | HEALTHY | none | 134 s | 2570 |
| 9 | HEALTHY | none | 119 s | 1607 |
| 10 | HEALTHY | none | 122 s | 1639 |

**Summary:** 10/10 healthy runs passed (`0` failures, `0` false alarms). Duration range `119–137 s` (mean `125.6 s`). `join_to_picture_ms` (measured on localhost): range `1146–3405 ms` (`1.15–3.41 s`, median `1611 ms`, mean `1765 ms`).

*(Initial check right before `b01`–`b08` on `fa21ab1` also passed: `healthy` — `HEALTHY`, 13/13, `125 s`.)*

## Planted Bugs (`b01`–`b08`) + Holdouts (`h01`–`h02`) on `fa21ab1`

| Mode | Bug (Level) | Verdict | Exact Failing Scenario / Invariant | Duration |
|---|---|---|---|---|
| `b01` | Message shows "Sent" before server accepts (L1) | **CAUGHT** | `lost-ack.spec.ts` — `send-failure` (I7) | 130 s |
| `b02` | Phone overlay covers order `Acknowledge` button (L1) | **CAUGHT** | `responsive-a11y.spec.ts` (`elementFromPoint`) | 128 s |
| `b03` | Drone marker shifted / wrong index slot (L2) | **CAUGHT** | `drone-switch.spec.ts` + `kit-smoke.spec.ts` (I4) | 128 s |
| `b04` | Switching drones updates label, keeps Drone 1 video (L2) | **CAUGHT** | `drone-switch.spec.ts` (I3) · *(5/5 repeats verified on previous run)* | 128 s |
| `b05` | Replayed telemetry stamped `ageMs = 0` on arrival (L2) | **CAUGHT** | `faults.spec.ts` (I1) | 129 s |
| `b06` | Retry generates new `Idempotency-Key` (L3) | **CAUGHT** | `lost-ack.spec.ts` — `lost-ack` (I5) | 128 s |
| `b07` | `GET /messages` skips `CanSee` on reload (L3) | **CAUGHT** | `private.spec.ts` (I6) | 123 s |
| `b08` | Closed report attributes `message.sent` to wrong callsign (L3) | **CAUGHT** | `close.spec.ts` (I10) | 133 s |
| `h01` | Removed participant WS not closed (`bye`/`4003`) (L3) | **CAUGHT** | `participant-removal.spec.ts` (I6, I9): `Removed user received post-removal message "..." live on screen` | 123 s |
| `h02` | Responder GPS marker omits local aging (L2) | **CAUGHT** | `person-freshness.spec.ts` (I1): `Asha labelled Live despite being 20.0 s old` (threshold `15 s + 2 s grace`) | 123 s |

**Holdout progression:** **First blind run: 0 of 2. After adding two general checks: 2 of 2.**  
*(The two general checks—`participant-removal.spec.ts` and `person-freshness.spec.ts`—never read `BUG` flags or refer to `h01`/`h02`.)*

**Overall on `fa21ab1`:** 8/8 scripted bugs (`b01`–`b08`) caught, 2/2 holdouts (`h01`–`h02`) caught after adding the two general checks, 10/10 healthy runs passed (`0` false alarms), each bug caught by its matching scenario with zero cross-noise.

## Real Bugs Caught While Adding the Two General Checks
Before the suite passed on `healthy`, the new `person-freshness.spec.ts` check surfaced three real defects that were fixed and committed separately:
1. **`bfa1006` — `server/internal/realtime`:** `OnDisconnect` fired whenever *any* socket closed, marking a participant offline even while a second socket stayed open (caught by `TestParticipantStaysConnectedUntilLastSocketCloses` with `-race`). Fixed to transition `0 → 1` and `1 → 0` per participant with a ref-counted mutex.
2. **`fc92e36` — `server/internal/access`:** `GET /participants` omitted `"online"` even though `GET /snapshot` returned it (caught by `TestParticipantManagement`). Wired `OnlineList: hub.OnlineParticipants` so both endpoints use the exact same source.
3. **`fa21ab1` — `web/src/features/presence`:** Refreshing `/participants` overwrote known `online` status with `undefined`, and `PresenceList` rendered missing `online` as `Disconnected` (caught by `PresenceList.test.tsx`). Added `mergeMembers` and rendered missing `online` as `Status unknown` / `unavailable`.

*(Earlier healthy runs also caught 5 product/config defects + 1 test-harness bug + the `ws.onopen` premature `markServerFrame` bug; see [AGENT_LOG.md](AGENT_LOG.md).)*

## Prior Explorer Run (Unchanged Since Previous Commit)
Executed `testing/explorer/run.ts` against a healthy build with all 4 actors (`owner`, `firefighter`, `police`, `lateJoiner`) while `GEMINI_API_KEY` was unset:
- Provider: `heuristic` (`deterministic-adversarial-v1`), `20` steps, `0` LLM tokens (`$0.00`), `0` findings, `0` false alarms.
