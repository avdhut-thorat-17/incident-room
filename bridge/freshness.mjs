/**
 * Freshness & ordering guards for the FlytBase starter kit's three traps (§2.2):
 *  1. Old values are replayed on subscribe -> compute age from source timestamp, not arrival time.
 *     Battery, attitude, and flight_status have no timestamp -> keep stale until a fresh heartbeat (<3s) arrives.
 *  2. Delayed messages have jitter -> drop any reading older than the last accepted timestamp.
 *  3. video-stutter runs at 3 fps (handled in WhepDroneVideo: <10 fps for 3s => delayed).
 */

export const HEARTBEAT_FRESH_MS = 3_000;
export const TELEMETRY_STALE_MS = 10_000;

/**
 * Accepts a timestamped reading only if its source timestamp is >= prevTimestamp.
 * Returns { accept, ageMs, nextTimestamp }.
 */
export function acceptTimestamped(prevTimestamp, incomingTimestamp, nowMs) {
  if (typeof incomingTimestamp !== 'number' || !Number.isFinite(incomingTimestamp)) {
    return { accept: false, ageMs: null, nextTimestamp: prevTimestamp };
  }
  if (typeof prevTimestamp === 'number' && incomingTimestamp < prevTimestamp) {
    return { accept: false, ageMs: null, nextTimestamp: prevTimestamp };
  }
  const ageMs = Math.max(0, Math.round(nowMs - incomingTimestamp));
  return { accept: true, ageMs, nextTimestamp: incomingTimestamp };
}

/**
 * Returns true only when a heartbeat with source system_time < 3s old has arrived.
 */
export function isHeartbeatFresh(lastHeartbeatSystemTime, nowMs) {
  if (typeof lastHeartbeatSystemTime !== 'number' || !Number.isFinite(lastHeartbeatSystemTime)) {
    return false;
  }
  const ageMs = Math.max(0, nowMs - lastHeartbeatSystemTime);
  return ageMs < HEARTBEAT_FRESH_MS;
}

/**
 * Convert a bridged starter-kit drone state into a drone-sim/1 telemetry frame.
 */
export function buildTelemetryFrame(state, nowMs) {
  const hbFresh = isHeartbeatFresh(state.lastHeartbeatTs, nowMs);
  const hbAgeMs =
    typeof state.lastHeartbeatTs === 'number'
      ? Math.max(0, Math.round(nowMs - state.lastHeartbeatTs))
      : null;
  const posAgeMs =
    typeof state.lastPositionTs === 'number'
      ? Math.max(0, Math.round(nowMs - state.lastPositionTs))
      : null;

  // Frame age is always derived from the source timestamp (position or heartbeat), never arrival time.
  let frameAgeMs = TELEMETRY_STALE_MS + 1;
  if (posAgeMs !== null && hbAgeMs !== null) {
    frameAgeMs = Math.min(posAgeMs, hbAgeMs);
  } else if (posAgeMs !== null) {
    frameAgeMs = posAgeMs;
  } else if (hbAgeMs !== null) {
    frameAgeMs = hbAgeMs;
  }

  const core = {};
  const fields = {
    heartbeat_fresh: hbFresh,
    attitude_stale: !hbFresh,
    battery_stale: !hbFresh,
    flight_status_stale: !hbFresh,
  };

  if (hbAgeMs !== null) fields.heartbeat_age_ms = hbAgeMs;
  if (posAgeMs !== null) fields.position_age_ms = posAgeMs;

  if (state.global_position?.position) {
    const gp = state.global_position;
    core.position = {
      lat: gp.position.latitude,
      lon: gp.position.longitude,
      altAglM: gp.position.height ?? 0,
    };
    fields.gps_satellites = gp.position.gps_satellites;
    fields.elevation_m = gp.position.elevation;
    if (gp.speed) {
      fields.speed_h_ms = gp.speed.horizontal;
      fields.speed_v_ms = gp.speed.vertical;
    }
    if (gp.home_position) {
      fields.home_distance_m = gp.home_position.distance;
    }
  }

  if (state.attitude) {
    core.attitude = { headingDeg: state.attitude.yaw ?? 0 };
    fields.roll_deg = state.attitude.roll;
    fields.pitch_deg = state.attitude.pitch;
  }

  if (state.battery) {
    core.battery = { pct: state.battery.percent ?? 0 };
    fields.battery_voltage = state.battery.voltage;
    fields.battery_temp_c = state.battery.temperature;
    fields.remaining_flight_s = state.battery.remaining_flight_time;
  }

  if (state.flight_status) {
    core.flightState = state.flight_status.flight_status;
    fields.flight_mode = state.flight_status.mode;
    fields.in_air = state.flight_status.in_air;
    fields.armed = state.flight_status.armed;
  }

  if (state.video) {
    fields.video_enabled = Boolean(state.video.enabled);
    if (typeof state.video.url === 'string') {
      fields.video_url = state.video.url;
    }
  }

  if (typeof state.name === 'string') {
    fields.drone_name = state.name;
  }

  return {
    t: 'telemetry',
    ageMs: frameAgeMs,
    core,
    fields,
  };
}
