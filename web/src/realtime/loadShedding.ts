export type NetProfileMode = 'normal' | 'low';

/**
 * Priority shedding order from §6.8 (first to shed at index 0).
 * Orders, alerts, incident status, zones, and messages are NEVER shed.
 */
export const SHEDDING_ORDER = [
  'live_video',
  'full_res_images',
  'telemetry_detail',
  'positions_rate',
] as const;

export const HIGH_RTT_THRESHOLD_MS = 1_500;
export const ENTER_LOW_AFTER_MS = 10_000;
export const LEAVE_LOW_AFTER_MS = 30_000;

export interface SheddingDecisions {
  mode: NetProfileMode;
  liveVideoAllowed: boolean;
  fullResImagesAllowed: boolean;
  telemetryIntervalMs: number;
  positionsIntervalMs: number;
  /** Durable events (orders, alerts, status, zones, messages) are always delivered. */
  durableAlwaysOn: true;
}

export interface AdaptiveProfileState {
  mode: NetProfileMode;
  highRttSinceMs: number | null;
  goodRttSinceMs: number | null;
  saveData: boolean;
  manualLow: boolean;
}

export function createAdaptiveProfile(opts?: { saveData?: boolean; manualLow?: boolean }): AdaptiveProfileState {
  const saveData = opts?.saveData ?? false;
  const manualLow = opts?.manualLow ?? false;
  return {
    mode: saveData || manualLow ? 'low' : 'normal',
    highRttSinceMs: null,
    goodRttSinceMs: null,
    saveData,
    manualLow,
  };
}

/**
 * Update network profile from an RTT sample (§6.8):
 * - Enter low when RTT > 1.5 s continuously for 10 s, saveData is true, or user toggles low.
 * - Leave low after 30 s of good RTTs (<= 1.5 s) when saveData and manualLow are false.
 */
export function recordRttSample(
  state: AdaptiveProfileState,
  rttMs: number,
  nowMs: number,
): AdaptiveProfileState {
  if (state.saveData || state.manualLow) {
    return { ...state, mode: 'low', highRttSinceMs: null, goodRttSinceMs: null };
  }

  if (rttMs > HIGH_RTT_THRESHOLD_MS) {
    const highSince = state.highRttSinceMs ?? nowMs;
    const enterLow = state.mode === 'normal' && nowMs - highSince >= ENTER_LOW_AFTER_MS;
    return {
      ...state,
      mode: enterLow ? 'low' : state.mode,
      highRttSinceMs: highSince,
      goodRttSinceMs: null,
    };
  }

  const goodSince = state.goodRttSinceMs ?? nowMs;
  const leaveLow = state.mode === 'low' && nowMs - goodSince >= LEAVE_LOW_AFTER_MS;
  return {
    ...state,
    mode: leaveLow ? 'normal' : state.mode,
    highRttSinceMs: null,
    goodRttSinceMs: goodSince,
  };
}

export function setManualLow(state: AdaptiveProfileState, manualLow: boolean): AdaptiveProfileState {
  return {
    ...state,
    manualLow,
    mode: manualLow || state.saveData ? 'low' : state.mode,
    highRttSinceMs: null,
    goodRttSinceMs: null,
  };
}

export function sheddingForMode(mode: NetProfileMode): SheddingDecisions {
  if (mode === 'low') {
    return {
      mode,
      liveVideoAllowed: false,
      fullResImagesAllowed: false,
      telemetryIntervalMs: 5_000, // 0.2 Hz
      positionsIntervalMs: 5_000,
      durableAlwaysOn: true,
    };
  }
  return {
    mode,
    liveVideoAllowed: true,
    fullResImagesAllowed: true,
    telemetryIntervalMs: 1_000,
    positionsIntervalMs: 1_000,
    durableAlwaysOn: true,
  };
}
