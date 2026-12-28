import crypto from 'node:crypto';
import http from 'node:http';
import { io } from 'socket.io-client';
import WebSocket from 'ws';
import { acceptTimestamped, buildTelemetryFrame } from './freshness.mjs';

const KIT_URL = process.env.KIT_URL ?? 'http://localhost:4000';
const ORG_ID = process.env.ORG_ID ?? 'flytbase';
const BRIDGE_PORT = Number(process.env.BRIDGE_PORT ?? '8091');
const SIM_SHARED_SECRET = process.env.SIM_SHARED_SECRET ?? '';

const DRONE_ATTRIBUTES = [
  'heartbeat',
  'global_position',
  'attitude',
  'battery',
  'flight_status',
  'alerts',
  'video',
];

const SERVER_KICK_RETRY_MS = 1000;
const REJECTED_RETRY_MS = 2000;

/** @type {Map<string, any>} */
const devices = new Map();
/** @type {Map<string, any>} */
const droneStates = new Map();
/** @type {Set<string>} */
const subscribedTopics = new Set();
/** @type {Map<string, { id: string, profile: string, ws: WebSocket, timer: NodeJS.Timeout, closed: boolean }>} */
const sessions = new Map();

let kitStatus = 'connecting';
let socket = null;

function ensureDroneState(deviceId, name) {
  let st = droneStates.get(deviceId);
  if (!st) {
    st = {
      id: deviceId,
      name: name ?? deviceId,
      lastHeartbeatTs: null,
      lastPositionTs: null,
      lastAlertTs: null,
      heartbeat: null,
      global_position: null,
      attitude: null,
      battery: null,
      flight_status: null,
      video: null,
    };
    droneStates.set(deviceId, st);
  } else if (name) {
    st.name = name;
  }
  return st;
}

function subscribeTopic(topic) {
  if (subscribedTopics.has(topic)) return;
  subscribedTopics.add(topic);
  if (socket?.connected) {
    socket.emit('Subscribe', { topic });
  }
}

function handleTopic(eventName, payload) {
  const now = Date.now();
  if (eventName === 'devices' && Array.isArray(payload)) {
    for (const dev of payload) {
      if (!dev?.id) continue;
      devices.set(dev.id, dev);
      if (dev.type === 'drone') {
        ensureDroneState(dev.id, dev.name);
        for (const attr of DRONE_ATTRIBUTES) {
          subscribeTopic(`${ORG_ID}/${dev.id}/telemetry/${attr}`);
        }
      }
    }
    return;
  }

  const parts = String(eventName).split('/');
  if (parts.length !== 4 || parts[2] !== 'telemetry') return;
  const [, deviceId, , attr] = parts;
  const st = ensureDroneState(deviceId);

  switch (attr) {
    case 'heartbeat': {
      const check = acceptTimestamped(st.lastHeartbeatTs, payload?.system_time, now);
      if (!check.accept) return;
      st.lastHeartbeatTs = check.nextTimestamp;
      st.heartbeat = payload;
      break;
    }
    case 'global_position': {
      const check = acceptTimestamped(st.lastPositionTs, payload?.timestamp, now);
      if (!check.accept) return;
      st.lastPositionTs = check.nextTimestamp;
      st.global_position = payload;
      break;
    }
    case 'attitude':
      st.attitude = payload;
      break;
    case 'battery':
      st.battery = payload;
      break;
    case 'flight_status':
      st.flight_status = payload;
      break;
    case 'video':
      st.video = payload;
      break;
    case 'alerts': {
      const check = acceptTimestamped(st.lastAlertTs, payload?.timestamp, now);
      if (!check.accept) return;
      st.lastAlertTs = check.nextTimestamp;
      forwardAlertToSessions(deviceId, payload);
      break;
    }
  }
}

function forwardAlertToSessions(deviceId, alert) {
  if (!alert?.code) return;
  const isBatteryWarn = alert.code === 'LOW_BATTERY' || alert.code === 'CRITICAL_BATTERY';
  const frame = isBatteryWarn
    ? {
        t: 'warning',
        code: alert.code,
        severity: alert.level === 'error' ? 'critical' : 'warning',
        active: true,
        message: String(alert.message ?? alert.code),
      }
    : {
        t: 'event',
        kind: String(alert.code).toLowerCase(),
        data: { message: String(alert.message ?? ''), level: alert.level, timestamp: alert.timestamp },
      };

  for (const sess of sessions.values()) {
    if (sess.profile === deviceId && sess.ws.readyState === WebSocket.OPEN) {
      sess.ws.send(JSON.stringify(frame));
    }
  }
}

function connectKit() {
  socket = io(KIT_URL, {
    auth: { 'org-id': ORG_ID },
    reconnection: true,
    reconnectionDelay: 1000,
    reconnectionDelayMax: 5000,
  });

  socket.on('connect', () => {
    kitStatus = 'connected';
    subscribeTopic('devices');
    for (const topic of subscribedTopics) {
      socket.emit('Subscribe', { topic });
    }
    console.log(JSON.stringify({ msg: 'kit connected', kitUrl: KIT_URL, orgId: ORG_ID }));
  });

  socket.on('connect_error', (err) => {
    kitStatus = 'reconnecting';
    console.warn(JSON.stringify({ msg: 'kit connect_error', err: err.message }));
    // Manual retry when middleware rejects the handshake (copied from starter kit socket-client.ts).
    if (!socket.active) {
      setTimeout(() => {
        if (socket && !socket.connected) socket.connect();
      }, REJECTED_RETRY_MS);
    }
  });

  socket.on('disconnect', (reason) => {
    kitStatus = reason === 'io client disconnect' ? 'disconnected' : 'reconnecting';
    console.warn(JSON.stringify({ msg: 'kit disconnected', reason }));
    // Manual reconnect after server kick (copied from starter kit socket-client.ts).
    if (reason === 'io server disconnect') {
      setTimeout(() => {
        if (socket) socket.connect();
      }, SERVER_KICK_RETRY_MS);
    }
  });

  socket.onAny((eventName, payload) => {
    handleTopic(eventName, payload);
  });
}

function isAuthorized(req) {
  if (!SIM_SHARED_SECRET) return true;
  const auth = req.headers.authorization ?? '';
  const prefix = 'Bearer ';
  if (!auth.startsWith(prefix)) return false;
  const given = Buffer.from(auth.slice(prefix.length));
  const expected = Buffer.from(SIM_SHARED_SECRET);
  if (given.length !== expected.length) return false;
  return crypto.timingSafeEqual(given, expected);
}

function readJson(req) {
  return new Promise((resolve, reject) => {
    let body = '';
    req.on('data', (chunk) => {
      body += chunk;
      if (body.length > 65_536) reject(new Error('body too large'));
    });
    req.on('end', () => {
      try {
        resolve(body ? JSON.parse(body) : {});
      } catch (err) {
        reject(err);
      }
    });
    req.on('error', reject);
  });
}

function sendJson(res, status, data) {
  res.writeHead(status, { 'Content-Type': 'application/json; charset=utf-8' });
  res.end(JSON.stringify(data));
}

function startSession(reqBody) {
  const id = String(reqBody.id ?? crypto.randomUUID());
  const ingestUrl = String(reqBody.ingestUrl ?? '');
  const ingestToken = String(reqBody.ingestToken ?? '');
  const profile = String(reqBody.profile ?? 'drone-1');
  if (!ingestUrl || !ingestToken) {
    throw new Error('ingestUrl and ingestToken are required');
  }

  stopSession(id);
  const ws = new WebSocket(ingestUrl, {
    headers: { Authorization: `Bearer ${ingestToken}` },
  });

  const sess = { id, profile, ws, timer: null, closed: false };
  sessions.set(id, sess);

  ws.on('open', () => {
    const st = ensureDroneState(profile);
    const hello = {
      t: 'hello',
      protocol: 'drone-sim/1',
      drone: { externalId: profile, name: st.name ?? profile },
      fields: [
        { key: 'heartbeat_fresh', label: 'Heartbeat fresh', kind: 'bool' },
        { key: 'heartbeat_age_ms', label: 'Heartbeat age', unit: 'ms', kind: 'number' },
        { key: 'position_age_ms', label: 'Position age', unit: 'ms', kind: 'number' },
        { key: 'battery_voltage', label: 'Voltage', unit: 'V', kind: 'number' },
        { key: 'remaining_flight_s', label: 'Remaining', unit: 's', kind: 'number' },
        { key: 'gps_satellites', label: 'GPS sats', kind: 'number' },
        { key: 'video_url', label: 'Video URL', kind: 'string' },
      ],
      video: { available: Boolean(st.video?.enabled) },
    };
    ws.send(JSON.stringify(hello));

    sess.timer = setInterval(() => {
      if (sess.closed || ws.readyState !== WebSocket.OPEN) return;
      const cur = droneStates.get(profile);
      if (!cur) return;
      const frame = buildTelemetryFrame(cur, Date.now());
      ws.send(JSON.stringify(frame));
    }, 500);
  });

  ws.on('close', () => {
    sess.closed = true;
    if (sess.timer) clearInterval(sess.timer);
    sessions.delete(id);
  });

  ws.on('error', (err) => {
    console.warn(JSON.stringify({ msg: 'ingest ws error', sessionId: id, err: err.message }));
  });

  return { id, profile, status: 'starting' };
}

function stopSession(id) {
  const sess = sessions.get(id);
  if (!sess) return false;
  sess.closed = true;
  if (sess.timer) clearInterval(sess.timer);
  try {
    sess.ws.close();
  } catch {
    // ignore
  }
  sessions.delete(id);
  return true;
}

const server = http.createServer(async (req, res) => {
  res.setHeader('Access-Control-Allow-Origin', '*');
  res.setHeader('Access-Control-Allow-Headers', 'Content-Type, Authorization');
  res.setHeader('Access-Control-Allow-Methods', 'GET, POST, DELETE, OPTIONS');
  if (req.method === 'OPTIONS') {
    res.writeHead(204);
    res.end();
    return;
  }

  const url = new URL(req.url ?? '/', `http://${req.headers.host ?? 'localhost'}`);

  if (req.method === 'GET' && url.pathname === '/healthz') {
    sendJson(res, 200, {
      status: 'ok',
      kit: kitStatus,
      kitUrl: KIT_URL,
      drones: droneStates.size,
      sessions: sessions.size,
    });
    return;
  }

  if (req.method === 'GET' && url.pathname === '/devices') {
    sendJson(res, 200, { devices: [...devices.values()] });
    return;
  }

  if (req.method === 'GET' && url.pathname === '/state') {
    const now = Date.now();
    const out = {};
    for (const [id, st] of droneStates.entries()) {
      out[id] = buildTelemetryFrame(st, now);
    }
    sendJson(res, 200, { kit: kitStatus, drones: out });
    return;
  }

  if (req.method === 'POST' && url.pathname === '/sessions') {
    if (!isAuthorized(req)) {
      sendJson(res, 401, { error: 'unauthorized' });
      return;
    }
    try {
      const body = await readJson(req);
      sendJson(res, 201, startSession(body));
    } catch (err) {
      sendJson(res, 400, { error: err instanceof Error ? err.message : 'invalid request' });
    }
    return;
  }

  if (req.method === 'DELETE' && url.pathname.startsWith('/sessions/')) {
    if (!isAuthorized(req)) {
      sendJson(res, 401, { error: 'unauthorized' });
      return;
    }
    const id = url.pathname.slice('/sessions/'.length);
    sendJson(res, 200, { stopped: stopSession(id), id });
    return;
  }

  sendJson(res, 404, { error: 'not found' });
});

connectKit();
server.listen(BRIDGE_PORT, '0.0.0.0', () => {
  console.log(JSON.stringify({ msg: 'bridge listening', port: BRIDGE_PORT, kitUrl: KIT_URL }));
});
