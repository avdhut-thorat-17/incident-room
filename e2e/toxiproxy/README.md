# Network Fault Testing (Toxiproxy)

Toxiproxy sits in front of the API HTTP/WebSocket endpoint (`127.0.0.1:18080` → `host.docker.internal:8080`).

> **Note:** Toxiproxy only covers TCP (HTTP/WebSocket). Test WebRTC video faults (freeze, disconnect, low battery, telemetry lag) with the simulator console on port `8090` (§14).

## Run

```sh
docker compose -f e2e/toxiproxy/docker-compose.yml up -d
./e2e/toxiproxy/faults.sh latency    # 1800ms +/- 200ms RTT -> low-bandwidth mode
./e2e/toxiproxy/faults.sh bandwidth  # 50 KB/s downstream cap
./e2e/toxiproxy/faults.sh stall      # 15s stall -> offline banner + idle disconnect
./e2e/toxiproxy/faults.sh reset      # TCP RST -> reconnect + resume by lastSeq
./e2e/toxiproxy/faults.sh clear      # restore normal link
```

## Phase 8 Gate Scenario

1. Load Incident Room through `http://127.0.0.1:18080`.
2. Run `./e2e/toxiproxy/faults.sh stall` (or go offline in browser DevTools) for 2 minutes.
3. Compose 3 messages (each stays marked `Not sent yet` in IndexedDB).
4. Run `./e2e/toxiproxy/faults.sh clear` (or reconnect).
5. Confirm each message appears exactly once with both `occurred_at` and `recorded_at`.
