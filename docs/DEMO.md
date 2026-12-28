# Demo Walkthrough

## 1. Launch

```sh
cp .env.example .env
make demo
```

Wait until you see the seeded invite links printed in the terminal. Open the **responder** link (`http://localhost:5173/j#<token>`) in a browser.

## 2. Join & Map Freshness

1. Enter a name and organisation (no account required) and tap **Join**.
2. Observe the live incident header timer, viewer-link freshness banner, and lazy-loaded MapLibre map with the named `site.geojson` layer.
3. Observe the 4 simulated field crews moving (`bin/bots`), including one stationary crew and one crew going silent.

## 3. Drone Fault Injection

Open the simulator console at `http://localhost:8090`:
- Trigger **stop telemetry**, **lag telemetry**, **low battery**, or **freeze video** and verify the freshness state degrades honestly with icon + word + age.
- Trigger **spot person** or **tank failure** to inject a simulator event into the hash-chained event log.

## 4. Field Actions & Comms

- On a phone-width viewport, use the 56 px bottom action bar (**Report**, **Message**, **Drone view**, **Need help**).
- Note that all API responses enforce `eventlog.CanSee` and rate limits on `/join`, `/messages`, and `/media`.

## 5. Offline & Recovery

Follow [e2e/toxiproxy/README.md](../e2e/toxiproxy/README.md) to apply `latency`, `bandwidth`, `stall`, and `reset` TCP faults and observe adaptive load shedding and idempotent outbox flush.

## 6. Close, Verify & Export Report

As owner, call `POST /api/v1/incidents/<id>/close`:
1. Call with `{"confirm": false}` first to inspect `offlineCount`.
2. Call with `{"confirm": true}` to seal the event log, revoke sessions & invites, disconnect WS sockets, and delete the LiveKit room.
3. With `Authorization: Bearer $OPERATOR_KEY`:
   - `GET /api/v1/incidents/<id>/review/verify` — confirms gapless hash chain.
   - `GET /api/v1/incidents/<id>/review/timeline` — supports filters and dual timestamps (`> 5 s`).
   - `GET /api/v1/incidents/<id>/review/replay?at=<RFC3339>&viewAs=<pid>` — reconstructs what one participant knew at time `T`.
   - `GET /api/v1/incidents/<id>/review/report?format=html` — printable, auto-escaped HTML report with the final SHA-256 hash.
