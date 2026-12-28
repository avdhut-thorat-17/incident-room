import ws from 'k6/ws';
import { check, sleep } from 'k6';
import { Trend } from 'k6/metrics';

// Fan-out benchmark (§9.5): target p95 < 500 ms across 100 concurrent sockets.
const fanoutLagMs = new Trend('fanout_lag_ms');

export const options = {
  vus: 100,
  duration: '30s',
  thresholds: {
    fanout_lag_ms: ['p(95)<500'],
  },
};

const WS_URL = __ENV.WS_URL; // e.g. ws://localhost:8080/api/v1/incidents/<id>/ws
const COOKIE = __ENV.SESSION_COOKIE; // e.g. ir_s_<id>=<token>

export default function () {
  if (!WS_URL || !COOKIE) {
    throw new Error('Set WS_URL and SESSION_COOKIE env vars before running k6');
  }

  const res = ws.connect(
    WS_URL,
    { headers: { Cookie: COOKIE, Origin: __ENV.ORIGIN || 'http://localhost:8080' } },
    function (socket) {
      socket.on('open', function () {
        socket.send(JSON.stringify({ t: 'hello', v: 1, lastSeq: 0 }));
      });

      socket.on('message', function (raw) {
        try {
          const frame = JSON.parse(raw);
          if (frame.t === 'event' && frame.event && frame.event.recordedAt) {
            const lag = Date.now() - Date.parse(frame.event.recordedAt);
            if (Number.isFinite(lag) && lag >= 0) {
              fanoutLagMs.add(lag);
            }
          }
        } catch {
          // ignore malformed frame
        }
      });

      socket.setInterval(function () {
        socket.send(JSON.stringify({ t: 'ping', t0: Date.now() }));
      }, 3000);

      socket.setTimeout(function () {
        socket.close();
      }, 25000);
    },
  );

  check(res, { 'status is 101': (r) => r && r.status === 101 });
  sleep(1);
}
