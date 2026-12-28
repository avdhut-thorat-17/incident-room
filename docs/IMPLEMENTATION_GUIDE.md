# Incident Room: Implementation Guide

Live incident response product for the FlytBase hiring assignment. This file is the single source of truth for the build.

## 0. Rules for the IDE agent

1. Read this whole file before writing code. Then implement **one phase at a time**, in order (§12).
2. After each numbered step: run `make check`, then commit with the message given. Never commit a failing state.
3. At each **phase gate**, stop, report what passed and failed, and wait for approval.
4. Do not invent library APIs. Check the installed version's source or docs before calling anything you are unsure of.
5. Pin versions and commit lockfiles. Do not adopt a release younger than 14 days.
6. No secrets in git. Use `.env` (ignored) and `.env.example` (committed).
7. Do not add features, services or dependencies that are not here. Propose them in `docs/DECISIONS.md` first.
8. Every API query is scoped by the incident ID **from the session**, never one trusted from the client.
9. Never render live information without a freshness state (§6.4). This is a hard product rule.
10. If something here is wrong or contradictory, say so and propose a fix. Do not silently work around it.

## 1. Product understanding

**The problem:** the best live view of an incident is locked inside the drone operator's tool, and what people on the ground know never gets back.

**The product:** a browser-based, per-incident room. Outsiders join by link in seconds, see one shared picture, contribute to it, and leave behind a tamper-evident record.

**Three things that matter most.** Get these right before polishing anything.

| Priority | Property | Failure it prevents |
|---|---|---|
| 1 | Honest freshness | Acting on a frozen picture |
| 2 | Scoped, revocable access | Outsiders seeing other data, or seeing anything after close |
| 3 | Ordered, complete record | "Who knew what, when" cannot be answered |

### 1.1 Assumptions (verify these)

| ID | Assumption | If wrong |
|---|---|---|
| A1 | FlytBase has **not** supplied a simulator, so we build one behind a defined protocol (§6.9). **Check the assignment email first.** | Write one adapter from theirs to our protocol. Nothing else changes. |
| A2 | The operator authenticates with an operator key. This stands in for Cockpit's login, because permanent accounts are out of scope. | Replace one middleware. |
| A3 | One region, one server. Design targets: 100 participants and 4 drones per incident, 10 concurrent incidents. | See §9.4 for the scale path. |
| A4 | Ground is flat for camera footprint estimates. | Add a terrain model later. |
| A5 | The product supplements radio. It is not a safety-certified system. | Say so in the UI and README. |

## 2. Scope

**Must have:** every FR in the requirements (FR-1.1 to FR-5.3), every NFR in §8, and every moment in §6. See the traceability tables in §13.

**Stretch, only after Phase 10:** server-side video recording (LiveKit Egress), Valkey-backed multi-instance, push-to-talk audio, photo annotation, PDF report.

**Never:** drone control, permanent accounts, native apps, real drone hardware.

## 3. System architecture

### 3.1 Context

```mermaid
flowchart LR
  subgraph People
    OWN[Owner / Operator\ndesktop]
    FLD[Field participant\nphone, weak network]
    REM[Remote participant\nlaptop]
    REV[Reviewer\nvia operator]
  end
  subgraph IR[Incident Room]
    WEB[Web app PWA]
    API[Go API + realtime hub]
    SFU[LiveKit SFU]
    DB[(PostgreSQL + PostGIS)]
    FS[(Blob storage)]
  end
  SIM[Drone simulator\nstands in for Cockpit]

  OWN --> WEB
  FLD --> WEB
  REM --> WEB
  REV --> WEB
  WEB -- HTTPS writes --> API
  WEB <-- WebSocket state + events --> API
  WEB <-- WebRTC video --> SFU
  SIM -- WebSocket telemetry --> API
  SIM -- WebRTC drone video --> SFU
  API --> DB
  API --> FS
  API -- room + token admin --> SFU
```

### 3.2 Shape: a modular monolith

One Go binary for the API and realtime hub, plus separate processes for the SFU and the simulator. Microservices would add failure modes and buy nothing at this scale.

| Module (`internal/`) | Owns | Must not |
|---|---|---|
| `access` | invites, sessions, roles, authorization | know about maps or drones |
| `eventlog` | append, sequence, hash chain, queries by audience | be bypassed by any other writer |
| `realtime` | WebSocket connections, per-incident dispatcher, presence | write domain data directly |
| `incident` | lifecycle, status, close | |
| `mapping` | features, versions, geofence checks | |
| `comms` | messages, groups, receipts, requests | |
| `drone` | ingest protocol, telemetry, warnings, footprint | depend on the simulator's code |
| `media` | uploads, blob store, LiveKit tokens | expose public URLs |
| `review` | timeline, replay, export | mutate anything |
| `freshness` | pure state function | do I/O |

### 3.3 Two data lanes

This is the central design decision.

| | Durable lane | Ephemeral lane |
|---|---|---|
| Carries | messages, markers, zones, joins, connection changes, warnings, orders | positions, telemetry, presence pings |
| Delivery | ordered, replayable, never dropped | latest value wins, safe to drop |
| Stored | `events` (append-only) | `positions`, `telemetry` (sampled at 1 Hz max) |
| Client write | HTTPS POST with idempotency key | WebSocket frame |

### 3.4 Flow of a durable write

```mermaid
sequenceDiagram
  participant C as Sender
  participant A as API
  participant D as Postgres
  participant H as Dispatcher
  participant R as Recipients
  C->>A: POST /messages (Idempotency-Key)
  A->>D: BEGIN, lock incident row, seq+1, insert event, COMMIT
  A-->>C: 201 {seq}
  A->>H: notify(incidentId)
  H->>D: SELECT events WHERE seq > cursor ORDER BY seq
  H->>R: event (only to its audience)
  R->>A: cursor {seq} (means delivered)
```

## 4. Technology stack (all open source)

| Layer | Choice | Licence | Why |
|---|---|---|---|
| Backend | Go 1.26+, `chi`, `coder/websocket`, `slog` | BSD / MIT / ISC | Cheap concurrency for many sockets |
| DB access | `pgx` v5, `sqlc`, `goose` | MIT | Typed SQL, no ORM surprises |
| Database | PostgreSQL 17 + PostGIS 3.5 | PostgreSQL / GPL-2 | Transactions, geometry, triggers |
| Video | LiveKit server 1.x, `server-sdk-go/v2`, `livekit-client` 2.x | Apache-2.0 | SFU with simulcast, TCP/TURN fallback |
| Frontend | React 19, TypeScript 6.0, Vite 8, Zustand 5, Tailwind 4 | MIT / Apache-2.0 | Small, well understood |
| Map | MapLibre GL JS 6, `terra-draw` + MapLibre adapter, Turf 7 | BSD / MIT | No API key or per-load fee |
| Tiles | Protomaps PMTiles extract of the demo area | BSD code, ODbL data | Self-hosted. Show OSM attribution. |
| Offline | `vite-plugin-pwa`, `idb` | MIT / ISC | App shell and outbox |
| Blobs | Local volume behind a `BlobStore` interface | n/a | S3-compatible later |
| Proxy / TLS | Caddy 2 | Apache-2.0 | Automatic HTTPS |
| Tests | `go test`, testcontainers-go, Vitest, Playwright, k6, Toxiproxy | MIT / Apache / AGPL (k6) | |
| Run | Docker Compose | Apache-2.0 | One command for evaluators |

TypeScript stays on 6.0 because tooling may lag behind 7.

**Rejected, with reasons**

| Option | Reason |
|---|---|
| Kafka / NATS | One server and one database. A broker adds operations for no benefit. |
| Redis / Valkey now | In-process hub is enough. A `Bus` interface keeps the door open. |
| LiveKit data channels for events | We need ordering, replay, audience filtering and persistence, so we own that path. |
| Firebase / Supabase Realtime / Google Maps | Hosted dependency, or weaker control over ordering and audience. |
| MinIO | Community distribution has been wound down; a local volume is enough. |

## 5. Data model

All IDs are UUIDv7. All times are `timestamptz`, truncated to microseconds in Go before hashing.

```sql
CREATE TABLE incidents (
  id uuid PRIMARY KEY,
  title text NOT NULL,
  kind text NOT NULL,                    -- fire, missing_person, flood ...
  site_id text NOT NULL,
  status text NOT NULL CHECK (status IN ('active','contained','closed')),
  started_at timestamptz NOT NULL,
  ended_at timestamptz,
  last_seq bigint NOT NULL DEFAULT 0,
  last_hash bytea NOT NULL DEFAULT ''
);

CREATE TABLE invites (
  id uuid PRIMARY KEY,
  incident_id uuid NOT NULL REFERENCES incidents,
  role text NOT NULL CHECK (role IN ('operator','responder','observer')),
  token_hash bytea NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL,
  max_uses int,
  uses int NOT NULL DEFAULT 0,
  revoked_at timestamptz
);

CREATE TABLE participants (
  id uuid PRIMARY KEY,
  incident_id uuid NOT NULL REFERENCES incidents,
  display_name text NOT NULL,
  org text NOT NULL,                     -- Fire, Police, Medical, Utility, Site ...
  role text NOT NULL,                    -- owner, operator, responder, observer
  callsign text NOT NULL,                -- "F2", "P1": short and sayable
  joined_at timestamptz NOT NULL,
  left_at timestamptz,
  removed_at timestamptz,
  UNIQUE (incident_id, callsign)
);

CREATE TABLE sessions (
  id uuid PRIMARY KEY,
  participant_id uuid NOT NULL REFERENCES participants,
  token_hash bytea NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz
);

CREATE TABLE events (
  incident_id uuid NOT NULL REFERENCES incidents,
  seq bigint NOT NULL,
  id uuid NOT NULL UNIQUE,
  type text NOT NULL,
  actor_id uuid,                         -- null = system or simulator
  audience uuid[],                       -- null = everyone
  occurred_at timestamptz NOT NULL,      -- when it happened (estimated)
  recorded_at timestamptz NOT NULL,      -- when the server got it
  client_msg_id text,
  body text NOT NULL,                    -- canonical JSON, exactly as hashed
  prev_hash bytea NOT NULL,
  hash bytea NOT NULL,
  PRIMARY KEY (incident_id, seq),
  UNIQUE (incident_id, actor_id, client_msg_id)
);

CREATE TABLE groups (id uuid PRIMARY KEY, incident_id uuid NOT NULL, name text NOT NULL);
CREATE TABLE group_members (group_id uuid, participant_id uuid,
  added_at timestamptz NOT NULL, removed_at timestamptz,
  PRIMARY KEY (group_id, participant_id, added_at));

CREATE TABLE map_features (              -- projection of feature.* events
  id uuid, version int, incident_id uuid NOT NULL,
  kind text NOT NULL,                    -- incident_area, no_go, hazard, staging,
                                         -- search_sector, person, poi
  callsign text NOT NULL, label text NOT NULL,
  geom geometry(Geometry,4326) NOT NULL,
  status text,                           -- reported, assigned, reached, resolved
  assigned_group uuid,
  created_by uuid, created_at timestamptz NOT NULL,
  superseded_at timestamptz,
  PRIMARY KEY (id, version));

CREATE TABLE receipts (event_id uuid, participant_id uuid,
  delivered_at timestamptz, seen_at timestamptz, acked_at timestamptz,
  ack_response text, PRIMARY KEY (event_id, participant_id));

CREATE TABLE delivery_cursors (          -- answers "what had X received at time T"
  incident_id uuid, participant_id uuid, up_to_seq bigint, at timestamptz NOT NULL,
  PRIMARY KEY (incident_id, participant_id, up_to_seq));

CREATE TABLE requests (
  id uuid PRIMARY KEY, incident_id uuid NOT NULL, requester_id uuid NOT NULL,
  kind text NOT NULL,                    -- look_here, stay_on_me, show_again
  target geometry(Geometry,4326), target_feature_id uuid,
  status text NOT NULL,                  -- open, accepted, done, declined, cancelled
  drone_id uuid, updated_at timestamptz NOT NULL);

CREATE TABLE media (
  id uuid PRIMARY KEY, incident_id uuid NOT NULL, uploader_id uuid,
  kind text NOT NULL,                    -- photo, voice, clip, drone_keyframe
  mime text NOT NULL, bytes bigint NOT NULL, sha256 bytea NOT NULL,
  storage_key text NOT NULL, thumb_key text,
  captured_at timestamptz NOT NULL, location geometry(Point,4326),
  heading_deg real, audience uuid[]);

CREATE TABLE drones (id uuid PRIMARY KEY, incident_id uuid NOT NULL,
  external_id text NOT NULL, name text NOT NULL, descriptors jsonb NOT NULL,
  attached_at timestamptz NOT NULL, detached_at timestamptz);

CREATE TABLE telemetry (incident_id uuid, drone_id uuid,
  observed_at timestamptz NOT NULL, received_at timestamptz NOT NULL, fields jsonb NOT NULL);
CREATE INDEX ON telemetry (incident_id, drone_id, observed_at);

CREATE TABLE positions (incident_id uuid, participant_id uuid,
  observed_at timestamptz NOT NULL, received_at timestamptz NOT NULL,
  geom geometry(Point,4326) NOT NULL, accuracy_m real, heading_deg real,
  source text NOT NULL CHECK (source IN ('gps','manual')));
CREATE INDEX ON positions (incident_id, participant_id, observed_at);
```

**Integrity rules (in migrations)**

- A trigger rejects every `UPDATE` and `DELETE` on `events`.
- Triggers reject `INSERT`/`UPDATE`/`DELETE` on all record tables (everything except `sessions` and `invites`) once `incidents.status = 'closed'`. Derive `incident_id` through the event for `receipts`, and through `groups` for `group_members`.
- The app's DB role is not the table owner and has no `UPDATE`/`DELETE` on `events`.

## 6. Key mechanisms

### 6.1 Access and security

- **Invite link:** `https://<host>/j#<token>`. The token is 256-bit random, base64url. It sits in the URL **fragment**, so it never reaches server logs or `Referer` headers. Only its SHA-256 is stored.
- **One link per role.** Responder, observer and operator links are separate, individually expirable and revocable. Show each as a link and a QR code.
- **Join:** the person enters name and organisation (two fields, no account), then `POST /api/v1/join {token, name, org}`.
- **Session:** opaque random token, stored hashed, in a cookie `ir_s_<incidentId>`: `HttpOnly; Secure; SameSite=Lax`, path `/api/v1` (so `/join` receives it too). Opaque beats JWT here because revocation must be immediate.
- **Rejoin:** if `/join` receives a valid cookie for that invite's incident, it restores the same participant and callsign. No duplicate people after a phone reload.
- **CSRF:** check `Origin` on all writes and on the WebSocket upgrade.
- **Owner controls:** participant list, remove participant, rotate link, transfer or share command.
- **Outsider isolation:** there is no endpoint that lists incidents for a participant.

| Action | owner | operator | responder | observer |
|---|:-:|:-:|:-:|:-:|
| See shared picture | ✓ | ✓ | ✓ | ✓ |
| Send messages, add markers, share media | ✓ | ✓ | ✓ | ✓ |
| Share own position | ✓ | ✓ | ✓ | optional |
| Create or change zones and incident area | ✓ | ✓ | ✓ | |
| Accept drone requests, attach drones | ✓ | ✓ | | |
| Invite, remove, close | ✓ | | | |
| Review after close (operator key) | ✓ | ✓ | | |

Command has no separate role: the fire commander is a responder, and responders can draw zones. Every change is attributed, so misuse is visible.

After close, outsiders get nothing. Insurers and regulators receive an **exported report** from the operator, not access.

### 6.2 Event log, ordering, integrity

Every durable change goes through `eventlog.Append`, in one transaction:

```sql
UPDATE incidents SET last_seq = last_seq + 1
 WHERE id = $1 AND status <> 'closed'
 RETURNING last_seq, last_hash;          -- row lock serialises writers per incident
INSERT INTO events (...);
UPDATE incidents SET last_hash = $2 WHERE id = $1;
-- update projection tables, then COMMIT
```

This gives a gapless sequence per incident, and commit order equals sequence order. A rollback also rolls back the counter.

`hash = SHA256(prev_hash ‖ canonical(incident_id, seq, id, type, actor_id, sorted audience, occurred_at, recorded_at, body))`, with length-prefixed fields. `review.Verify` recomputes the chain. The final hash is printed on the report, so later tampering is detectable even by a DB admin who bypasses triggers.

**Idempotency:** the client generates `client_msg_id` once per action. A retry returns the original event with `200`.

**Event types:** `incident.{started,status_changed,closed}`, `invite.{created,revoked}`, `participant.{joined,left,removed,connection_changed,role_changed}`, `feature.{created,updated,status_changed,removed}`, `message.sent`, `media.shared`, `request.{created,updated}`, `drone.{attached,detached,warning,warning_cleared,connection_changed}`, `alert.raised`, `rollcall.{started,answered,closed}`, `sim.event`.

### 6.3 Realtime protocol

`GET /api/v1/incidents/{id}/ws`, JSON frames, `{"t": "...", ...}`.

| Direction | Frame | Purpose |
|---|---|---|
| C→S | `hello {v, lastSeq}` | resume point |
| C→S | `ping {t0}` every 3 s | liveness and clock offset |
| C→S | `position {lat, lon, accuracyM, headingDeg, fixAgeMs, source}` | |
| C→S | `cursor {seq}` | received up to here |
| C→S | `seen {eventIds}` | rendered on screen |
| C→S | `visibility {hidden}` | app backgrounded |
| C→S | `netprofile {mode: "normal"\|"low"}` | |
| S→C | `welcome {serverTime, participantId}` | |
| S→C | `snapshot {seq, state}` | first load or large gap |
| S→C | `event {seq, id, type, ...}` | durable lane |
| S→C | `state {kind, key, ageMs, data}` | ephemeral lane |
| S→C | `pong {t0, serverTime}` | |
| S→C | `bye {reason}` | `closed`, `removed`, `revoked` |

**Dispatcher:** one goroutine per active incident owns the subscriber set and processes "join" and "new event" serially. On join it replays visible events after `lastSeq`, then adds the connection. This removes the snapshot-versus-stream race.

**Backpressure:** each connection has a durable queue (cap 1024) and an ephemeral map keyed by source (latest wins). If the durable queue overflows, **close** with code 4008 and let the client resume. Never silently drop a durable event.

Other close codes: 4001 incident closed, 4003 removed or revoked.

**Reconnect:** exponential backoff 0.5 s to 10 s with jitter. Also retry on the browser's `online` and `visibilitychange` events.

**Liveness:** the server marks a participant disconnected after 12 s with no frame. The client marks itself disconnected after 10 s with no server frame.

**Private events:** clients see gaps in `seq` because of audiences. That is expected. Do not build client-side gap detection.

### 6.4 Freshness engine

Five states, one pure function, used everywhere.

| Source | Live | Delayed | Stale | Disconnected |
|---|---|---|---|---|
| Viewer's own link (since last server frame) | ≤5 s | 5–10 s | | >10 s or socket closed |
| Participant position (fix age) | ≤15 s | 15–45 s | >45 s | no socket frame for 12 s |
| Drone telemetry, per field | ≤3 s | 3–10 s | >10 s | drone link silent 15 s |
| Drone or field video (since last frame) | ≤1.5 s | 1.5–5 s | >5 s | track or room lost |

**Unavailable** means never received, removed, or not provided.

**The rule that matters:**

```ts
type Fresh = 'live' | 'delayed' | 'stale' | 'disconnected' | 'unavailable';

// effective state shown = worse of the source and the viewer's own link
function effective(source: Fresh, viewerLink: Fresh): Fresh {
  if (source === 'unavailable') return 'unavailable';
  const rank = { live: 0, delayed: 1, stale: 2, disconnected: 3 } as const;
  return rank[source] >= rank[viewerLink as keyof typeof rank] ? source : viewerLink as Fresh;
}
```

- The **client** recomputes every second from a local timer. Things must decay even when no message arrives.
- The **server** runs the same thresholds to record transitions in history. Debounce: record a change only if it holds for 5 s.
- Go and TypeScript implementations share fixtures in `testdata/freshness.json`.
- Show state with **icon + word + age** ("Stale · 34 s"), never colour alone. Stale map icons become hollow and grey. Stale video is dimmed with a large age overlay.
- When the viewer is offline, show a full-width banner: "You are offline. Everything shown is as of 02:14:33."

**Silent is not the same as stationary.** Silent: no updates arriving. Stationary: updates arriving, but moved less than 15 m in 10 min (configurable, 60 s for demos). Show them as different alerts.

**Why silent:** show what we know. "Left", "App in background (last seen 40 s ago)", or "Connection lost". Never guess that someone is injured or safe.

### 6.5 Time

Never trust a phone's wall clock.

- Senders report **age**, not timestamps: `fixAgeMs = Date.now() - position.timestamp`.
- Server: `observed_at = received_at - age`.
- Client: estimate offset from ping/pong: `offset = serverTime - (t0 + t1) / 2`. Keep the sample with the lowest round trip.
- Offline messages carry `composedAgeMs`. The record keeps both `occurred_at` and `recorded_at`, so the timeline can show "sent 02:14:10, received 02:16:55". This settles the disputed-order moment.

### 6.6 Audience and visibility

- Audience is `everyone`, selected people, or a group. **Resolve it to participant IDs at send time** and freeze it.
- One function, `CanSee(event, participant)`, is used by the dispatcher, snapshot, replay and media download. No second implementation anywhere.
- Tell users that direct and group messages are recorded and visible to the operator in review.

### 6.7 Did it land?

`queued` (sender's device) → `recorded` (server) → `delivered` (recipient's cursor passed it) → `seen` (on screen) → `acknowledged` (tapped).

- The sender sees per-recipient status, with each recipient's connection state.
- `order` priority requires acknowledgement. Unacked recipients are listed, and their alert repeats every 15 s.
- "Delivered" means the device got it, not that a person read it. Label it that way.

### 6.8 Weak and lost networks

**Shed load in this order (first to go at the top):**

1. Live video (show last keyframe, marked with its age)
2. Full-resolution images (thumbnails only)
3. Telemetry detail (reduce to 0.2 Hz)
4. Positions (reduce rate)
5. Never shed: orders, alerts, incident status, zones, messages

Enter low mode when round trip exceeds 1.5 s for 10 s, the browser reports `saveData`, or the user toggles it. Leave after 30 s of good round trips.

- **Outbox** in IndexedDB: actions show "Not sent yet" until the server confirms. Flush in order on reconnect.
- **Text never waits for media.** Post the message first and attach the upload when it finishes.
- Images: resize on the device to 1600 px longest edge plus a 320 px thumbnail. Re-encoding through canvas also strips EXIF. Send location as an explicit field.
- PWA caches the shell and last snapshot, rendered as **disconnected**.
- On `bye closed|removed`, wipe cached incident data. A device that is offline keeps its cache until it reconnects. Document this limit.
- Map tiles: cache the incident's bounding box.

**Browser limits, stated honestly:** phones suspend background tabs, so location sharing stops when the screen locks. Use the Screen Wake Lock API while "Share my location" is on, tell the user to keep the app open, and report "app in background" to others. Geolocation and camera require **HTTPS**. iOS Safari has no Vibration API.

### 6.9 Drones

**Simulator protocol (`drone-sim/1`).** The simulator opens `GET /api/v1/ingest` with a bearer token scoped to one incident and one drone.

```jsonc
{"t":"hello","protocol":"drone-sim/1",
 "drone":{"externalId":"sim-a","name":"Dock 1 · M30T"},
 "fields":[{"key":"wind_ms","label":"Wind","unit":"m/s","kind":"number"}],
 "video":{"available":true}}

{"t":"telemetry","ageMs":40,
 "core":{"position":{"lat":0,"lon":0,"altAglM":60},
         "attitude":{"headingDeg":90},
         "camera":{"pitchDeg":45,"yawDeg":95,"hfovDeg":70,"vfovDeg":43,"mode":"thermal"},
         "battery":{"pct":31},
         "flightState":"hovering"},
 "fields":{"wind_ms":4.2,"link_quality":"good"}}

{"t":"warning","code":"LOW_BATTERY","severity":"critical","active":true,"etaSeconds":90,
 "message":"Returning to dock"}

{"t":"event","kind":"person_detected","data":{"lat":0,"lon":0,"confidence":0.8}}
```

- Every `core` block is optional. A missing block renders as **Unavailable**.
- `fields` is free-form (FR-3.3). Render unknown keys generically, using the descriptor if present and the raw key if not.
- Freshness is tracked **per field**. A field that stops arriving goes stale on its own.
- Cap: 100 fields, 4 KB per frame, 5 Hz. Escape all strings.

**Starting a drone:** the simulator exposes `POST /sessions {incidentId, ingestUrl, ingestToken, livekitUrl, livekitToken, profile}` and `DELETE /sessions/{id}`, protected by a shared secret. Attaching a drone in the UI calls this. The sim's LiveKit token is publish-only and limited to that room.

**Camera footprint** ("where is the drone looking?"). Flat-ground estimate. `h` = height above ground, `θ` = pitch below horizontal, `ψ` = camera yaw clockwise from north.

```
nearAngle = θ + vfov/2
farAngle  = max(θ - vfov/2, 5°)
for angle in (nearAngle, farAngle):
    d = h / tan(angle)                      // ground distance, clamp to 500 m
    w = (h / sin(angle)) * tan(hfov/2)      // half width
    for side in (-w, +w):
        east  = d*sin(ψ) + side*cos(ψ)
        north = d*cos(ψ) - side*sin(ψ)
        lat = lat0 + north / 111320
        lon = lon0 + east / (111320 * cos(lat0))
```

Test: `h=60, θ=45°` puts the image centre 60 m ahead. Draw the polygon, label it "approximate view", and fade it with telemetry freshness. From it derive "Drone A can see you" and "Drone B can see this point".

**Low battery:** raise a banner before the drone leaves: "Drone A view ends in about 90 s".

**Simulator** (`/sim`, a separate Go module that does not import server code):

- 2 drones with **different** field sets, one with thermal mode
- scripted 15-minute fire scenario, loadable from YAML
- a console on port 8090 with buttons: freeze video, stop telemetry, lag telemetry, low battery, disconnect, spot person, tank failure, point camera at a location
- `bots` command that joins via invite link and walks 4 field crews, one of which goes stationary and one silent

The console stands in for Cockpit. It is not part of the product.

### 6.10 Video

- One LiveKit room per incident, **created explicitly** by the API. Set `room.auto_create: false`, so an old token cannot recreate a closed room.
- Tokens: issued by `POST .../media-token`, 10-minute TTL, subscribe for all, publish (camera and mic sources only) for responders and operators, no data publishing.
- `autoSubscribe: false`. Subscribe to a video only while it is on screen. Enable `adaptiveStream` and `dynacast`.
- **Publishing from the simulator:** `server-sdk-go` `NewLocalReaderTrack` with a looping H.264 Annex B reader and `ReaderTrackWithFrameDuration`. Prepare footage you have the right to use:

```bash
ffmpeg -i input.mp4 -an -r 30 -vf scale=1280:720 -c:v libx264 -profile:v baseline \
  -pix_fmt yuv420p -bf 0 -g 30 -x264-params repeat-headers=1 \
  -b:v 800k -maxrate 800k -bufsize 400k -f h264 drone_a.h264
```

- **Frozen picture detection:** use `requestVideoFrameCallback` to record the last frame time and run it through §6.4. A frozen `<video>` must never look normal.
- Limit: a camera that keeps sending the same image is not detected this way. Record it in known limitations.
- **View from inside:** "Go live" publishes the phone camera. Lower quality first on weak links.
- **Keeping it in the record:** the simulator uploads a drone keyframe every 10 s. The phone records its own live share as separate 10 s `MediaRecorder` files (stop and restart each time, so each file plays alone) and sends them through the outbox at the lowest priority.

### 6.11 Pointing at the same thing

- **Named site layer:** ship `site.geojson` with "Tank 1–4", "Warehouse A", "Building C", "North Access Road", gates and hydrants. This alone solves "which tank?".
- Every new marker or zone gets a short callsign (`Z1`, `H2`, `P1`) that people can say on radio. Tapping it in a message flies the map there.
- **Versioned zones:** an edit creates version n+1 and supersedes n. The old outline shows dashed and struck through for 60 s, and everyone gets "Z1 changed".
- **Geofence:** on each position, test against active `no_go` polygons (`orb/planar`). Two consecutive fixes inside: alert the person and command. If only the accuracy circle overlaps, say "may be inside".
- **Search sectors:** polygons with an assigned group. Each team sees its own highlighted.
- **Staging point:** a marker with distance and bearing from the viewer. Upwind choice is the human's job. Show wind direction if a drone reports it.
- **No GPS indoors:** manual "I am here" pin, marked `manual`. Always draw the accuracy circle.

### 6.12 Asking the drone team

A request is a target plus a status (`open → accepted → done | declined | cancelled`).

- **Look here:** long-press map, "Ask drone to look". The requester sees status changes.
- **Stay on us:** the target follows the requester's position. Show both sides "In drone view: yes / no". The product does not fly the drone.
- **Show again:** tap a person marker. The server lists which drones' footprints cover it now. The requester does not need to know which.

### 6.13 What people are told without looking

| Trigger | Who | How |
|---|---|---|
| Order | audience | full-screen, sound, vibrate, must acknowledge |
| Entered no-go zone | that person, command | full-screen |
| "I need help" button | everyone | full-screen, shows last position |
| Participant silent or stationary | command, operator | alert list |
| Drone low battery or lost | everyone viewing drones | banner |
| Zone created or changed | everyone | toast plus map highlight |

**Roll call:** command taps "Roll call", everyone targeted taps "OK", non-responders are listed with last position and state.

Unlock audio with the "Join" tap, or browsers will block the alert sound.

### 6.14 Closing

One ordered operation:

1. Warn the owner: "3 participants are offline and may hold unsent items."
2. Transaction, in this order: append `incident.closed`, revoke all sessions and invites, set `status='closed'`.
3. Send `bye closed` and close every socket.
4. Delete the LiveKit room.
5. Disconnect simulators.

Steps 3–5 must be retried until they succeed. Media is only served through the authorised API, so access stops at once. Late uploads are rejected and the sender is told they were not recorded.

### 6.15 Review and replay

- **Timeline:** all events with filters (person, org, type, map object, time). Show both times when they differ by more than 5 s.
- **Object history:** open `P1` to see first seen, who received it and when, who acknowledged, when marked reached.
- **Replay:** scrubber over map, positions, drone footprints, keyframes.
- **View as participant:** at time T, show events that pass `CanSee` and have `seq ≤` that participant's last cursor at or before T. This answers "what did they know?"
- **Catch-up for late joiners** (same data, live): status and duration, incident area, active zones and hazards, open orders and requests, last 10 key events, who is here. Built from rules, no LLM.
- **Handover:** outgoing commander writes a note, transfers command, both recorded.
- **Report export:** self-contained HTML (printable) plus JSON. Includes start/end, participants and times, key events, messages, media thumbnails, sim events, and final hash.

## 7. API

Base `/api/v1`. Errors: `{"error":{"code","message"}}`.

| Method and path | Who | Notes |
|---|---|---|
| `POST /incidents` | operator key | returns owner session |
| `POST /join` | invite token | rate limited |
| `GET /incidents/{id}/snapshot` | member | |
| `GET /incidents/{id}/ws` | member | upgrade |
| `POST /incidents/{id}/status` | owner, operator | |
| `POST /incidents/{id}/close` | owner | |
| `POST /incidents/{id}/leave` | member | |
| `POST, DELETE /incidents/{id}/invites` | owner | |
| `DELETE /incidents/{id}/participants/{pid}` | owner | |
| `POST, PATCH, DELETE /incidents/{id}/features` | role matrix | |
| `POST /incidents/{id}/messages` | member | `Idempotency-Key` |
| `POST /incidents/{id}/messages/{mid}/ack` | recipient | |
| `POST /incidents/{id}/groups` | owner, operator | |
| `POST, PATCH /incidents/{id}/requests` | member / operator | |
| `POST /incidents/{id}/rollcalls` | owner, operator | |
| `POST /incidents/{id}/rollcalls/{rid}/answer` | targeted member | |
| `POST /incidents/{id}/handover` | owner | note and command transfer |
| `POST /incidents/{id}/media`, `GET .../media/{mid}` | member, audience | |
| `POST /incidents/{id}/media-token` | member | LiveKit |
| `POST /incidents/{id}/drones` | operator | starts a sim session |
| `GET /incidents/{id}/review/{timeline,replay,report,verify}` | operator key | closed only |
| `GET /ingest` | sim token | upgrade |
| `GET /healthz, /readyz, /metrics` | internal | |

## 8. User interface

**Phone (field). Design this first.** One hand, gloves, glare, divided attention.

- Top bar: status, duration, **my connection state**.
- Body: map by default. Alerts stack above it.
- Bottom: four large buttons (at least 56 px): **Report** (photo + location + one tap category), **Message**, **Drone view**, **Need help**.
- Quick replies: "Copy", "Moving", "Clear", "Can't".
- People, timeline and telemetry sit in a bottom sheet.
- Dark theme, high contrast, large type.

**Desktop (command / operator).** Three columns: people and groups with freshness; map; drone video, requests and alerts. A timeline strip along the bottom.

**Review.** Timeline left, map right, scrubber below, "View as" selector.

The join screen loads first and stays small (under 100 KB gzip). Lazy-load the map and video. Alerts and status must work before the map appears.

## 9. Non-functional

### 9.1 Security checklist

- [ ] Two-incident IDOR test for every endpoint and the WebSocket
- [ ] Tokens hashed at rest, never logged
- [ ] `Referrer-Policy: no-referrer`, strict CSP, HSTS
- [ ] Rate limits on join, messages, uploads
- [ ] Upload size limits, MIME sniffing, no SVG or HTML uploads, `nosniff`
- [ ] All user and simulator text escaped, including map popups
- [ ] Location consent prompt, and sharing stops on leave or close
- [ ] No participant data in logs

### 9.2 Observability

JSON logs with `incident_id` and request ID. Metrics: open sockets, append latency, fan-out lag, slow-consumer disconnects, join-to-snapshot time (client beacon), ingest rate, upload failures.

### 9.3 Failure modes

| Failure | Behaviour |
|---|---|
| API restarts | Clients show disconnected, resume by `lastSeq`. Sessions survive in DB. |
| Postgres down | Writes fail, items stay in the outbox, `/readyz` fails. No in-memory acceptance. |
| LiveKit down | Video shows disconnected. Map and messages keep working. |
| Simulator dies | Drones turn stale, then disconnected. |
| UDP blocked | LiveKit falls back to TCP or TURN. |
| Disk full | Uploads rejected with a clear error. Alert on 80%. |

### 9.4 Scale path (document, do not build)

Implement `realtime.Bus` in memory. For more instances: a Valkey bus for notifications and presence, object storage for blobs, incident-sticky routing, monthly partitioning of `telemetry` and `positions`.

### 9.5 Targets to measure

| Measure | Target |
|---|---|
| Link tap to live picture, throttled slow 4G | under 10 s |
| Event fan-out p95, 100 connections | under 500 ms |
| Freshness state correct under injected faults | 100% of scripted cases |

## 10. Repository layout

```
incident-room/
  server/            cmd/api, internal/<modules §3.2>, migrations/, queries/
  web/               src/{app,features,realtime,freshness,offline,map,ui}
  sim/               cmd/sim, scenario/, console/, media/ (not committed)
  site/              site.geojson, tiles/ (not committed)
  testdata/          freshness.json
  e2e/               Playwright, k6, toxiproxy config
  deploy/            docker-compose.yml, Caddyfile, livekit.yaml
  docs/              REQUIREMENTS.md, ARCHITECTURE.md, DECISIONS.md, DEMO.md, LIMITATIONS.md
  scripts/           fetch-tiles.sh, prepare-video.sh
  .github/workflows/ci.yml
  Makefile  .env.example  .gitignore  README.md
```

`make` targets: `up`, `down`, `dev`, `test`, `lint`, `e2e`, `check` (lint + tests + build), `seed`, `demo`.

## 11. Git workflow

- Run `git init` before any code. `main` always builds.
- One branch per phase: `phase/N-name`.
- Conventional commits, one per numbered step. Include that step's tests.
- At the gate: `git checkout main && git merge --no-ff phase/N-name && git tag -a vN -m "Phase N"`.
- `.gitignore` first: `.env`, `node_modules/`, `dist/`, `bin/`, `*.pmtiles`, `*.h264`, `*.mp4`, `data/`, `coverage/`.
- Never rewrite `main`. Do not push unless asked.
- Keep the repository **private** unless FlytBase asks otherwise, because it contains their assignment text.

## 12. Build phases

Each numbered step is one commit. Every gate also requires `make check` green.

### Phase 0: Foundation (`phase/0-foundation`)

1. `git init`, `.gitignore`, README stub, this file and the requirements in `docs/`. → `chore: initialise repository`
2. Go server skeleton: config, `slog`, `chi`, `/healthz`, graceful shutdown. → `feat(server): skeleton with health check`
3. Web skeleton: Vite, React, TS strict, Tailwind, ESLint, Vitest. → `feat(web): skeleton`
4. Compose with PostGIS, LiveKit, Caddy; Makefile; `.env.example`. → `chore(deploy): local stack`
5. `goose` migrations for §5, triggers and DB roles; `sqlc`. → `feat(db): schema and immutability triggers`
6. CI: lint, test (testcontainers), build. → `ci: add pipeline`

**Gate:** `make up` works from a clean clone. A test proves `UPDATE events` fails. **Tag `v0`.**

### Phase 1: Access, presence, first deploy (`phase/1-access`)

1. Create incident with operator key; owner session. → `feat(access): create incident`
2. Role invites: create, revoke, expire; fragment links and QR. → `feat(access): invite links`
3. Join flow, session cookie, rejoin, rate limit, `Origin` check. → `feat(access): join without account`
4. Authorization middleware and role matrix, two-incident isolation tests. → `feat(access): scoped authorization`
5. Participant list, leave, remove, share command. → `feat(access): participant management`
6. Deploy to a VM with a real hostname and Caddy TLS. Open LiveKit ports. Script it. → `chore(deploy): https deployment`

Deploy now, not at the end. Phone location and camera need HTTPS, and WebRTC needs a real network test.

**Gate:** a phone on mobile data joins by QR in under 15 s. IDOR tests pass. **Tag `v1`.**

### Phase 2: Event log and realtime spine (`phase/2-realtime`)

1. `eventlog.Append` with sequence, idempotency, hash chain, `CanSee`. → `feat(eventlog): append-only ordered log`
2. Concurrency test: 100 parallel appends give a gapless, verifiable chain. → `test(eventlog): concurrency and integrity`
3. WebSocket endpoint, dispatcher, resume, backpressure, close codes. → `feat(realtime): per-incident dispatcher`
4. Client socket: reconnect, clock offset, cursor, store. → `feat(web): realtime client`
5. Freshness function in Go and TS with shared fixtures; viewer-link banner. → `feat(freshness): shared state function`
6. Join, leave, connect and disconnect events; presence list. → `feat(realtime): presence`
7. Incident status and running duration. → `feat(incident): status and timer`

**Gate:** kill and restart the API during activity; clients resume with no loss or duplicates. Going offline shows the banner within 10 s. **Tag `v2`.**

### Phase 3: Shared map and people (`phase/3-map`)

1. PMTiles script, MapLibre base map, attribution, `site.geojson` layer. → `feat(map): base and site layers`
2. Location consent, polling `getCurrentPosition` every 10 s, wake lock, manual pin. → `feat(web): position sharing`
3. Server ingest, sampling, fan-out, latest state in snapshot. → `feat(realtime): live positions`
4. People markers with freshness, accuracy circle, heading, background state. → `feat(map): participant freshness`
5. Silent and stationary detectors, alert list. → `feat(incident): silent and stationary alerts`
6. Incident area polygon, versioned. → `feat(mapping): incident area`

**Gate:** two real phones see each other move. Lock one: the other shows background or stale, never live. **Tag `v3`.**

### Phase 4: Drones (`phase/4-drones`)

1. Ingest protocol with auth, validation and limits. → `feat(drone): ingest protocol`
2. Simulator: 2 drones, different fields, YAML scenario. → `feat(sim): telemetry simulator`
3. Attach and detach from the UI (server starts a sim session). → `feat(drone): attach drones`
4. Drone card: state, telemetry, position, warnings, per-field freshness. → `feat(web): drone panel`
5. Footprint polygon with table tests; "can see you". → `feat(drone): camera footprint`
6. Warnings, battery countdown, sim events into the log. → `feat(drone): warnings`
7. Sim console fault buttons and field bots. → `feat(sim): fault injection and bots`

**Gate:** add an unknown telemetry field in YAML and it appears with no code change. Each fault produces the right state. **Tag `v4`.**

### Phase 5: Video (`phase/5-video`)

1. LiveKit rooms, token endpoint, `auto_create: false`. → `feat(media): livekit access`
2. Sim publishes looping video per drone. → `feat(sim): drone video`
3. Viewer: on-demand subscribe, freshness overlay, frozen detection. → `feat(web): drone view`
4. Drone keyframes every 10 s. → `feat(media): drone keyframes`
5. "Go live" from a phone, plus segmented recording. → `feat(media): field live view`

**Gate:** "freeze video" turns the view stale within 6 s on a phone. Test over mobile data. A removed participant cannot get a new token. **Tag `v5`.**

### Phase 6: Pointing and sharing (`phase/6-pointing`)

1. Markers and callsigns, drawing tools, versioned features. → `feat(mapping): markers and zones`
2. Supersede visuals and change notices. → `feat(mapping): zone versioning UI`
3. Geofence alerts. → `feat(mapping): no-go geofence`
4. Staging points and search sectors assigned to groups. → `feat(mapping): staging and sectors`
5. Media upload with authorised download and thumbnails. → `feat(media): photo sharing`
6. One-tap Report: photo, location, category, optional voice note. → `feat(web): field report`

**Gate:** a field report appears on everyone's map with its place and time. Changing a zone leaves no doubt which is current. **Tag `v6`.**

### Phase 7: Communication (`phase/7-comms`)

1. Messages to all, people or group, with map and media references. → `feat(comms): messaging and groups`
2. Delivered, seen, acknowledged; sender status view. → `feat(comms): receipts`
3. Orders: full-screen, sound, repeat, presets, "Need help". → `feat(comms): priority alerts`
4. Roll call. → `feat(comms): roll call`
5. Look here, stay on us, show again. → `feat(comms): drone requests`

**Gate:** Playwright with 4 browser contexts proves a direct message never reaches a third party, live or on reload. **Tag `v7`.**

### Phase 8: Weak and offline networks (`phase/8-offline`)

1. PWA shell, snapshot cache shown as disconnected. → `feat(offline): app shell and cache`
2. IndexedDB outbox with idempotent flush. → `feat(offline): outbox`
3. Low-bandwidth mode and priority shedding. → `feat(realtime): adaptive load shedding`
4. Image resize, resumable retry, text before media. → `feat(offline): media queue`
5. Toxiproxy tests: latency, bandwidth, stall, reset. → `test(e2e): network faults`

**Gate:** 2 minutes offline, send 3 items, reconnect: each appears once with both timestamps. **Tag `v8`.**

### Phase 9: Close, review, catch-up (`phase/9-review`)

1. Close sequence with retries and client wipe. → `feat(incident): close and revoke`
2. Timeline, filters, object history. → `feat(review): timeline`
3. Replay and "view as participant". → `feat(review): replay`
4. Catch-up panel and handover note. → `feat(review): catch-up and handover`
5. Report export and chain verification. → `feat(review): report export`

**Gate:** after close, every old cookie, link, socket, media URL and LiveKit token fails. The person-on-roof story can be reconstructed from the record alone. **Tag `v9`.**

### Phase 10: Hardening and submission (`phase/10-submission`)

1. Security checklist §9.1. → `fix(security): hardening pass`
2. k6 load test and results. → `test(load): fan-out benchmark`
3. Metrics and structured logging review. → `feat(obs): metrics`
4. Accessibility and phone usability pass. → `fix(web): field usability`
5. `make demo`: seeded incident, bots, scripted fire. → `feat(sim): one-command demo`
6. README, ARCHITECTURE, DECISIONS, LIMITATIONS, DEMO. → `docs: submission documentation`

**Gate:** a clean clone runs `make demo` following only the README. Every row in §13 is ticked. **Tag `v1.0`.**

## 13. Traceability

Tick each row only after testing it.

### 13.1 Moments (requirements §6)

| ✓ | Moment | Answer in product | Phase |
|---|---|---|---|
| ☐ | Pilot can't see the crews | Live positions with heading and age | 3 |
| ☐ | Commander counting heads | Group roster, hazard proximity, roll call | 3, 7 |
| ☐ | Searcher stops moving | Stationary alert with last position | 3 |
| ☐ | Where is the drone looking | Footprint, "can see you" | 4 |
| ☐ | Which tank | Named site layer, tap to highlight | 3 |
| ☐ | Nobody past this line | No-go zone, geofence alert | 6 |
| ☐ | The area changes | Versioned zone, superseded outline | 6 |
| ☐ | Where to set up | Staging marker with distance and bearing | 6 |
| ☐ | Search here next | Sectors assigned to groups | 6 |
| ☐ | Firefighter sees venting cylinder | One-tap hazard report, urgent | 6, 7 |
| ☐ | Drone spots a person | Person marker from sim event, confirmed by operator | 4, 6 |
| ☐ | Site staff know the building | Hazard note pinned to the structure | 6 |
| ☐ | A view from inside | Go live from phone | 5 |
| ☐ | Water is rising | Geotagged photo or live view | 5, 6 |
| ☐ | One to everyone | Order with acknowledgement | 7 |
| ☐ | One to one | Direct message | 7 |
| ☐ | One to a group | Group message | 7 |
| ☐ | Hands full | Full-screen short alert, sound, one-tap reply | 7 |
| ☐ | Did it land | Per-recipient delivery status | 7 |
| ☐ | Look behind building C | Look-here request | 7 |
| ☐ | Stay on us | Follow request, in-view indicator | 7 |
| ☐ | Two drones, one question | Footprint match picks the drone | 7 |
| ☐ | Is that still true | Viewer-link state degrades everything | 2, 8 |
| ☐ | Frozen picture | Frame-time detection | 5 |
| ☐ | Battery low | Countdown banner before it leaves | 4 |
| ☐ | Participant goes silent | Silent alert with known reason | 3 |
| ☐ | Bringing in the gas company | New link or QR, join in seconds | 1 |
| ☐ | Hazmat lead arrives | Catch-up panel | 9 |
| ☐ | Shift change | Handover note, command transfer | 9 |
| ☐ | Someone leaves | Left event, shown in roster | 1 |
| ☐ | It's over | Close revokes everything | 9 |
| ☐ | One week later | Object history and receipts | 9 |
| ☐ | Disputed order | Both timestamps, hash-chained order | 2, 9 |
| ☐ | Learning from it | Replay, view as participant | 9 |

To settle "order before or after the tank failed", the tank failure must itself be an event: a simulator event or a field report.

### 13.2 Functional and non-functional requirements

| ✓ | ID | Phase |
|---|---|---|
| ☐ | FR-1.1, 1.2, 1.3, 1.4, 1.6 | 1 |
| ☐ | FR-1.5 | 9 |
| ☐ | FR-2.1 | 2 |
| ☐ | FR-2.2, 2.4 | 3 |
| ☐ | FR-2.3 | 4, 5 |
| ☐ | FR-3.1, 3.3 | 4 |
| ☐ | FR-3.2 | 4, 5 |
| ☐ | FR-4.1, 4.3, 4.4 | 6 |
| ☐ | FR-4.2 | 7 |
| ☐ | FR-5.1, 5.2, 5.3 | 9 |
| ☐ | 8.1 Freshness | 2 to 5 |
| ☐ | 8.2 Devices | every gate, final pass 10 |
| ☐ | 8.3 Networks | 8 |
| ☐ | 8.4 Access | 1, 9 |
| ☐ | 8.5 Integrity | 2, 9 |

## 14. Testing

| Level | Covers |
|---|---|
| Unit | freshness fixtures, footprint, `CanSee`, hash chain, geofence |
| Integration (real Postgres) | authorization, idempotency, close, triggers |
| E2E (Playwright, several contexts) | join, message privacy, zones, catch-up, close |
| Network (Toxiproxy, sim faults) | every freshness state, resume, outbox |
| Load (k6) | 100 sockets fan-out |
| Manual | one Android and one iPhone on mobile data, in sunlight |

Toxiproxy only covers TCP. Test video faults with the sim console.

## 15. Submission

- [ ] Re-read the assignment email for deadline, format, simulator, and rules on AI assistance
- [ ] Live URL, with the operator key sent privately
- [ ] README: what it is, one-command run, architecture diagram, requirement coverage
- [ ] `DECISIONS.md`: one short record per choice (context, decision, rejected option, cost)
- [ ] `LIMITATIONS.md`: background location on phones, flat-ground footprint, repeated-image video, offline device cache, single instance, no drone video recording beyond keyframes, not a safety-certified system
- [ ] `DEMO.md` and a 5-minute video: QR join on a phone, crews and drone, no-go breach, private message and order acks, **freeze video and kill network**, late joiner, close, disputed-order replay

**Be ready to answer these without notes:**

1. Why a monolith, and what breaks first at 10x?
2. How is ordering guaranteed, and what happens to offline messages?
3. How do you know a picture is stale?
4. A link leaks to a journalist. What happens?
5. Why a server sequence and not client timestamps?
6. What can a DB admin still tamper with, and how would you know?

## 16. First prompt for the IDE

> Read `docs/IMPLEMENTATION_GUIDE.md` and `docs/REQUIREMENTS.md` fully. List any contradictions, missing decisions or risky assumptions. Then implement Phase 0 only, following §0 and §11. Stop at the gate and report.
