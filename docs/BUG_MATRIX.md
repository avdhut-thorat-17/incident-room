# Live Bug Matrix Results (Gate G3)

Generated on `2026-12-29` against the live **FlytBase starter kit** (`:4000/:8889`), Node **bridge** (`:8091`), **Incident Room Go API** (`:8080`), **Vite web app** (`:5173`), and **Google Chrome** (`channel: 'chrome'`).

Every row ran the **entire 9-test Playwright suite** (`testing/run-matrix.sh`). `BUG` was passed **only** to `bin/api` and unset before launching Playwright — `testing/` never reads `BUG`, product source, or `/api/v1/client-flags` (Rule §0.4).

| Mode | Planted Bug (Level) | Verdict | Exact Failing Scenario / Invariant | Duration |
|---|---|---|---|---|
| `healthy` | None (`BUG=""`) | **HEALTHY** | none (9/9 passed, 0 false alarms) | 55 s |
| `b01` | Message shows "Sent" before server accepts (L1) | **CAUGHT** | `lost-ack.spec.ts` — `send-failure` (I7) | 70 s |
| `b02` | Phone overlay covers order `Acknowledge` button (L1) | **CAUGHT** | `responsive-a11y.spec.ts` — `elementFromPoint` | 60 s |
| `b03` | Drone marker shifted / wrong index slot (L2) | **CAUGHT** | `drone-switch.spec.ts` + `kit-smoke.spec.ts` (I4) | 57 s |
| `b04` | Switching drones updates label, keeps Drone 1 video (L2) | **CAUGHT** | `drone-switch.spec.ts` (I3) | 48 s |
| `b05` | Replayed telemetry stamped `ageMs = 0` on arrival (L2) | **CAUGHT** | `faults.spec.ts` (I1) | 51 s |
| `b06` | Retry generates new `Idempotency-Key` (L3) | **CAUGHT** | `lost-ack.spec.ts` — `lost-ack` (I5) | 50 s |
| `b07` | `GET /messages` skips `CanSee` on reload (L3) | **CAUGHT** | `private.spec.ts` (I6) | 50 s |
| `b08` | Closed report attributes `message.sent` to wrong callsign (L3) | **CAUGHT** | `close.spec.ts` (I10) | 49 s |

**Summary:** 8/8 planted bugs caught (100% recall), 0 false alarms on healthy (100% precision), every bug caught by its exact expected invariant with zero cross-noise. Total matrix run time: **8 m 21 s**, **0 LLM tokens ($0.00)**.

## Real Bugs Caught on the Healthy Build Before Planting `b01`–`b08`
Running the suite live also caught **6 real defects** (recorded in [AGENT_LOG.md](AGENT_LOG.md)):
1. Duplicate `context.tracing.start()` in `testing/lib/actors.ts`
2. `403 Cross-origin request rejected` on `/api/v1/join` behind Vite dev proxy
3. `POST /invites` response key mismatch (`link` vs `invite.token` / `invite.url`)
4. `403` on non-browser Bearer-authenticated `GET /api/v1/ingest` WebSocket upgrade
5. `App.tsx` didn't refresh `members` on WS `participant.joined` (breaking live DM dropdown)
6. WCAG AA `color-contrast` failure on `bg-emerald-600` / `bg-sky-600` buttons (caught by `@axe-core/playwright`)
