import type { HarnessConfig } from './config.js';
import type { Ledger } from './ledger.js';

export interface KitDroneSnapshot {
  id: string;
  status: string;
  latitude: number;
  longitude: number;
  height: number;
  heading: number;
  battery: number;
}

export interface KitControlState {
  running: boolean;
  speed: number;
  tick: number;
  drones: Record<string, KitDroneSnapshot>;
}

export interface FaultRequest {
  kind:
    | 'socket-kick'
    | 'socket-refuse'
    | 'socket-delay'
    | 'socket-drop'
    | 'sim-offline'
    | 'video-freeze'
    | 'video-stutter'
    | 'video-degrade'
    | 'video-flicker';
  deviceId?: string;
  seconds?: number;
  value?: number;
}

/**
 * Thrown when a harness precondition fails (kit unreachable, video down, etc.).
 * Reported as INCONCLUSIVE — never blamed on the product (§3.1).
 */
export class InconclusiveError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'InconclusiveError';
  }
}

async function kitFetch(config: HarnessConfig, path: string, init?: RequestInit): Promise<Response> {
  let res: Response;
  try {
    res = await fetch(`${config.kitUrl}${path}`, {
      ...init,
      headers: { 'Content-Type': 'application/json', ...(init?.headers ?? {}) },
    });
  } catch (err) {
    throw new InconclusiveError(`Starter kit unreachable at ${config.kitUrl}${path}: ${String(err)}`);
  }
  if (!res.ok) {
    throw new InconclusiveError(`Starter kit ${path} returned HTTP ${res.status}`);
  }
  return res;
}

/**
 * Reset starter kit world before every scenario (§3.1):
 * clear faults -> sim reset -> sim start -> video start.
 */
export async function resetWorld(config: HarnessConfig, ledger: Ledger): Promise<KitControlState> {
  await kitFetch(config, '/api/control/fault', { method: 'DELETE' });
  await kitFetch(config, '/api/control/sim', { method: 'POST', body: JSON.stringify({ action: 'reset' }) });
  await kitFetch(config, '/api/control/sim', { method: 'POST', body: JSON.stringify({ action: 'start' }) });
  await kitFetch(config, '/api/control/video', { method: 'POST', body: JSON.stringify({ action: 'start' }) });
  ledger.record('harness', 'world.reset', { kitUrl: config.kitUrl });
  return getControlState(config);
}

export async function getControlState(config: HarnessConfig): Promise<KitControlState> {
  const res = await kitFetch(config, '/api/control/state');
  return (await res.json()) as KitControlState;
}

export async function injectFault(config: HarnessConfig, ledger: Ledger, fault: FaultRequest): Promise<void> {
  await kitFetch(config, '/api/control/fault', { method: 'POST', body: JSON.stringify(fault) });
  ledger.record('harness', 'fault.inject', { ...fault });
}

export async function clearFaults(config: HarnessConfig, ledger: Ledger): Promise<void> {
  await kitFetch(config, '/api/control/fault', { method: 'DELETE' });
  ledger.record('harness', 'fault.clear', {});
}
