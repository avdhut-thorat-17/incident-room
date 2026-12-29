# Incident Room: design document

Avdhut Thorat, FlytBase hiring assignment

## 1. How I built it

I did not hand the agent the whole problem at once. I split the work into small steps with one commit each, and checked each stage before moving on. The product came first (tags v0 to v1.0). Testing followed in four stages: connecting to the starter kit (g1), the test harness (g2), planted bugs (g3) and an explorer agent (g4).

The first test suite was committed before bugs b01 to b08. After a review of that suite I strengthened it with an offline-viewer test, reference video clips, a stutter check and repeat sampling. A fresh agent with no access to `testing/` then planted two hidden bugs, h01 and h02. First blind run: 0 of 2. After adding two general checks (without reading the bug flags or naming h01 or h02), I fixed the real presence bugs they exposed and reran everything on commit `fa21ab1`.

What I had to correct (full log in `docs/AGENT_LOG.md`):

- My first plan was drafted with AI and assumed there was no simulator, so the agent built one in Go, with LiveKit video. After reading the starter kit's code, I dropped that path, added a small Node bridge to the kit's data stream and reused its video player.
- The early stages stopped at unit and integration tests. Part 2 needs the running app tested as a user would, with evidence and bugs I can switch on.
- Live runs found five product or setup defects and one bug in the test code. The offline test later found that a reconnecting page showed "Live" before any data had arrived.
- Adding the person-freshness test uncovered three more real bugs: closing one of two sockets marked a person disconnected, `GET /participants` left out `"online"`, and the UI turned a missing `"online"` into "Disconnected".
- After my laptop slept overnight, the kit's clock was 83 minutes behind. The bridge marked every frame stale until a restart, which is why age is measured from the source's time.

## 2. The product

People join an incident's live map from a link, without an account. The main rule: nothing is shown without saying how fresh it is.

- **Backend:** Go with PostgreSQL and PostGIS. Every query is limited to the incident in the session cookie. Changes go into an ordered, hash-chained log, and a retry does not create a duplicate. One function decides who sees what, live and on reload.
- **Live updates:** one dispatcher per incident. Messages and records are queued and resumed after a reconnect. Positions and telemetry keep only the latest value, and slow down on weak networks. A person stays connected until their last socket closes.
- **Web app:** React and MapLibre. Cached data is wiped when the incident closes or the person is removed.
- **Kit bridge:** takes age from the kit's timestamps and drops older readings. Battery, attitude and flight status have no timestamp, so they stay stale until a recent heartbeat.
- **Video:** the kit's WHEP player. Under 10 fps is Delayed; no frames for 5 s is Stale.
- **Simplifications:** name and organisation only to join; one server; local run with a phone-sized screen instead of deployment; the kit's video server has no login, so a stream link still works after close; my old simulator and LiveKit code are still in the repo.

## 3. How the testing system works

Agents explore; ordinary code decides pass or fail. The test code imports nothing from the product and is never told which bug is on.

**What "correct" means.** The requirements give the rules below. The limits are my own choice: telemetry is Live up to 3 s, people up to 15 s, video is stale after 5 s, delivery within 3 s, 2 s grace and 30 m on the map.

| Rule | Rule |
|---|---|
| I1 Old data is never Live | I7 An unconfirmed send never shows Sent |
| I2 A frozen or stopped video is never Live | I8 One join creates one participant |
| I3 The video belongs to the selected drone | I9 A closed incident rejects old sessions |
| I4 A marker is within 30 m of the truth | I10 The closed record keeps the right author and order |
| I5 A shared item arrives exactly once | I11 No page errors or unexpected server errors |
| I6 A private message never reaches others | |

**The hard parts.** For video, the screen is compared with 150 reference frames from each of the four clips and the majority match wins. The most similar frames of different clips score 0.75 to 0.91, so I take the best match, not a fixed cut-off. For the map, the marker's screen position is converted back to coordinates and compared with the kit's last 3 s. For networks, incoming messages are held and released later, outgoing position frames are dropped while pings keep flowing, or the server accepts a send but the reply is cut.

## 4. Coverage

| Level | Tested in a real browser (13 tests in Chrome) | Not covered yet |
|---|---|---|
| L1 | False "Sent"; join, message, acknowledge, close and review; phone-sized layout | Usability; visual layout checks |
| L2 | Marker position; video freeze, drone switching and 3 fps stutter; telemetry and responder GPS age; join-to-picture time (recorded, local) | Full API-vs-screen diff; battery, geofence and jitter |
| L3 | Delivery once, single join, reload, network recovery, accessibility, permissions, removing a person mid-session, closed record, page errors | Soak test; load test on the running app (only an in-process Go test) |

## 5. Results

Each row is all 13 tests against a fresh server on commit `fa21ab1` with one bug switched on. All ten healthy runs passed (119 to 137 s, mean 125.6 s; initial check 125 s). Join-to-picture on localhost was 1.15 to 3.41 s, median 1.61 s, mean 1.77 s.

| Run | What the user would see (level) | Result | Caught by | Time |
|---|---|---|---|---|
| healthy ×10 | No bug switched on | Healthy | 13 of 13 tests passed each time | ~126 s |
| b01 | "Sent" shown before the server accepts (L1) | Caught | lost-ack: send failure (I7) | 130 s |
| b02 | Phone overlay covers Acknowledge (L1) | Caught | responsive layout test | 128 s |
| b03 | Drone marker in the wrong place (L2) | Caught | drone-switch and kit-smoke (I4) | 128 s |
| b04 | Label switches drone, video does not (L2) | Caught | drone-switch (I3); 5 of 5 repeats earlier | 128 s |
| b05 | Replayed telemetry looks new (L2) | Caught | faults (I1) | 129 s |
| b06 | A retry creates a duplicate message (L3) | Caught | lost-ack (I5) | 128 s |
| b07 | Private message visible after reload (L3) | Caught | private (I6) | 123 s |
| b08 | Closed report names the wrong author (L3) | Caught | close (I10) | 133 s |
| h01 hidden | Removed person stays connected (L3) | Caught | participant-removal (I6, I9) | 123 s |
| h02 hidden | Old responder position looks live (L2) | Caught | person-freshness (I1) | 123 s |

**First blind run: 0 of 2. After adding two general checks: 2 of 2.** All eight scripted bugs were also caught on the same commit. Because I wrote the checks and b01 to b08 together, the initial blind run on h01 and h02 was the fairer test:

- **h01:** removing someone blocked new requests and reloads, but left their open socket alive. A general removal test (remove mid-session, send a message, move a marker, check live and after reload) now catches it.
- **h02:** responder markers did not age locally after updates stopped. A general person-freshness test (drop only outbound position frames while pings keep flowing) now catches it at 20.0 s against a 17 s limit.

## 6. Where my tests were weak

- **Drone switching:** the first check only compared two live frames, so it depended on timing and could not spot swapped clips. It now matches against reference clips and skips blank first frames. b04 was then caught 5 of 5 times.
- **Skipped checks:** two checks in the fault test ran only if a condition held, so it could pass having checked nothing. Removing that showed that freezing the video actually drops the stream after about 4 s. The test now requires a freeze or a drop, and a separate check covers stutter.
- **Premature assumptions and real races:** the first removal check assumed a GPS update arrived immediately instead of polling until the owner's marker moved. Fixing that and running the person-freshness check then exposed three real presence bugs—multi-socket disconnect, missing `"online"` on `GET /participants`, and overwriting known presence in the client—each fixed with a failing-first test.
- **Old server:** a leftover server process once answered in place of the buggy one. The run script now stops if the port is busy or the server exits.

## 7. Explorer, cost and flakiness

The explorer drives the four users from the page's accessibility tree, one action at a time. A finding is replayed twice without a model before it is reported. It supports Gemini 2.5 Flash, but no key was set, so the run used a rule-based fallback: 20 steps, no findings, no tokens. I do not yet know what a model would find.

- The 13 core tests use no model, so they cost nothing in tokens. Ten runs in a row passed on `fa21ab1` with retries off.
- Faults affect the whole kit, so tests run one at a time. Freshness checks wait for 3 consecutive samples, 500 ms apart, with 2 s grace.
- The kit is reset before the drone and fault tests, and setup failures are reported as inconclusive.

## 8. Tools and models

**Product:** Go, chi, pgx, sqlc, goose, PostGIS, coder/websocket, React, TypeScript, Vite, Tailwind, Zustand, MapLibre, IndexedDB, Node, socket.io-client and the FlytBase starter kit. **Testing:** Playwright on Google Chrome, axe-core, ffmpeg. **Agents:** Antigravity coding agent for the staged build, and a separate agent for the hidden bugs. The explorer supports Gemini 2.5 Flash and OpenAI-compatible models, with a rule-based fallback.

## 9. With two more weeks

- Have a fresh agent plant a new hidden pair against the 13-test suite and report the blind result honestly.
- Run the explorer with a real model and record steps, tokens, findings and false alarms. Add battery, geofence and jitter tests.
- Run a 10-minute soak test and a 100-connection load test, put video behind the incident login, and try a shared message bus for more than one server.
