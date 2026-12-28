# Known Limitations

## Browser & Platform Limits

- **Background tab suspension:** Mobile browsers suspend background tabs, halting geolocation polling when the screen locks. The app uses the Screen Wake Lock API while sharing is active and surfaces `"app in background"` to others rather than guessing safety.
- **Geolocation & camera require HTTPS:** Outside `localhost`, mobile browsers block GPS and camera access unless served over TLS (see `scripts/deploy-vm.sh` and `deploy/Caddyfile.prod`).
- **iOS Safari Vibration API:** `navigator.vibrate` is unavailable on iOS Safari; priority alerts fall back gracefully to the full-screen overlay and optional Web Audio tone.
- **Offline cache lifetime:** On `bye closed|removed|revoked`, local IndexedDB incident data is wiped immediately. A device that is completely offline retains its cached snapshot until it reconnects and receives the revocation.

## Video & Telemetry Detection Limits

- **Static image freeze:** Freeze detection uses `requestVideoFrameCallback` to catch stalled decoders/streams, not a camera continuously encoding identical frames.
- **Keyframes from simulator:** Phone live sharing (`FieldGoLive`) records standalone 10 s `MediaRecorder` clips; periodic 10 s JPEG drone keyframe upload from `sim/cmd/sim/video.go` is not yet wired.
- **Toxiproxy scope:** Toxiproxy covers TCP (HTTP/WebSocket) faults only; WebRTC media faults must be injected via the simulator console on `:8090`.

## Manual Verification Items Still Pending

Automated unit, integration (real PostGIS), and build checks are green across all phases, but the following hardware/network checks have not yet been executed in this environment:

- Real VM HTTPS deployment + phone QR join over mobile data (Phase 1 gate)
- Two physical phones viewing each other's GPS movement and screen-lock decay (Phase 3 gate)
- Real looping `.h264` footage freeze test over mobile data (Phase 5 gate)
- Playwright 4-browser-context end-to-end DM privacy test (Phase 7 gate — server-side isolation is covered by `TestDirectMessagePrivacyReceiptsAndComms`)
- Interactive 2-minute offline Toxiproxy browser walkthrough (Phase 8 gate — outbox/resume logic is unit/integration tested)
- Live LiveKit room deletion token rejection & k6 100-socket run against live server (Phase 9/10 gates — in-process 100-subscriber fan-out is covered by `TestFanOut100SubscribersUnder500ms`)
