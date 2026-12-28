# k6 Fan-Out Load Test

Target from `docs/IMPLEMENTATION_GUIDE.md` §9.5:
- **100 concurrent WebSocket connections**, event fan-out **p95 < 500 ms**.

## Run

```sh
k6 run \
  -e WS_URL="ws://localhost:8080/api/v1/incidents/<INCIDENT_ID>/ws" \
  -e SESSION_COOKIE="ir_s_<INCIDENT_ID>=<TOKEN>" \
  -e ORIGIN="http://localhost:8080" \
  e2e/k6/fanout.js
```

Note: In-process 100-subscriber fan-out is also continuously tested in `server/internal/realtime/fanout_test.go` during `make check`.
