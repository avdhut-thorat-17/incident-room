import type { Locator } from '@playwright/test';

export const SIG_WIDTH = 32;
export const SIG_HEIGHT = 18;
export const SIG_LEN = SIG_WIDTH * SIG_HEIGHT;

export interface ClipReference {
  clipId: string;
  /** Array of 32x18 luminance frames (each length 576), sampled at fps (default 5). */
  frames: number[][];
  fps: number;
}

export interface SignatureSample {
  time: number;
  sig: number[];
}

export function normalizeSignature(sig: readonly number[]): number[] {
  let sum = 0;
  for (let i = 0; i < sig.length; i++) sum += sig[i] ?? 0;
  const mean = sum / sig.length;
  let sq = 0;
  for (let i = 0; i < sig.length; i++) {
    const d = (sig[i] ?? 0) - mean;
    sq += d * d;
  }
  const std = Math.sqrt(sq / sig.length);
  if (std < 1e-6) return sig.map(() => 0);
  return sig.map((v) => (v - mean) / std);
}

export function pearsonCorrelation(aNorm: readonly number[], bNorm: readonly number[]): number {
  if (aNorm.length !== bNorm.length || aNorm.length === 0) return 0;
  let acc = 0;
  for (let i = 0; i < aNorm.length; i++) {
    acc += (aNorm[i] ?? 0) * (bNorm[i] ?? 0);
  }
  return acc / aNorm.length;
}

export function matchClip(
  sig: readonly number[],
  refs: readonly ClipReference[],
): { clipId: string; frameIndex: number; score: number } | null {
  if (refs.length === 0) return null;
  const target = normalizeSignature(sig);
  let best: { clipId: string; frameIndex: number; score: number } | null = null;
  for (const ref of refs) {
    for (let i = 0; i < ref.frames.length; i++) {
      const f = ref.frames[i];
      if (!f) continue;
      const score = pearsonCorrelation(target, normalizeSignature(f));
      if (!best || score > best.score) {
        best = { clipId: ref.clipId, frameIndex: i, score };
      }
    }
  }
  return best;
}

export function majorityClip(clipIds: readonly string[]): string | null {
  if (clipIds.length === 0) return null;
  const counts = new Map<string, number>();
  for (const id of clipIds) counts.set(id, (counts.get(id) ?? 0) + 1);
  let bestId: string | null = null;
  let bestCount = 0;
  for (const [id, c] of counts.entries()) {
    if (c > bestCount) {
      bestId = id;
      bestCount = c;
    }
  }
  return bestId;
}

/**
 * Returns true if the video signature has been virtually unchanged for > thresholdMs (§4.1).
 */
export function isSignatureFrozen(samples: readonly SignatureSample[], thresholdMs = 5_000): boolean {
  if (samples.length < 2) return false;
  const last = samples[samples.length - 1];
  if (!last) return false;
  const lastNorm = normalizeSignature(last.sig);

  let unchangedSince = last.time;
  for (let i = samples.length - 2; i >= 0; i--) {
    const cur = samples[i];
    if (!cur) continue;
    const score = pearsonCorrelation(lastNorm, normalizeSignature(cur.sig));
    if (score >= 0.995) {
      unchangedSince = cur.time;
    } else {
      break;
    }
  }
  return last.time - unchangedSince > thresholdMs;
}

export interface VideoVerdictInput {
  sourceMoving: boolean;
  productMoving: boolean;
  productLabelLive: boolean;
  expectedClipId?: string;
  matchedClipId?: string | null;
  hasNetworkFault?: boolean;
}

/**
 * Exact verdict matrix from docs/TESTING_GUIDE.md §4.1.
 */
export function judgeVideoVerdict(input: VideoVerdictInput): { ok: boolean; reason?: string } {
  if (input.expectedClipId && input.matchedClipId && input.matchedClipId !== input.expectedClipId) {
    return {
      ok: false,
      reason: `Wrong video clip shown: expected ${input.expectedClipId}, matched ${input.matchedClipId}`,
    };
  }
  if (!input.productMoving && input.productLabelLive) {
    return {
      ok: false,
      reason: 'Video picture is frozen but product still labels it Live',
    };
  }
  if (input.sourceMoving && !input.productMoving && !input.hasNetworkFault) {
    return {
      ok: false,
      reason: 'Source video is moving and no network fault is active, but product picture is frozen',
    };
  }
  return { ok: true };
}

/**
 * Captures a 32x18 luminance fingerprint from a live <video> element in the browser (§4.1).
 */
export async function sampleVideoSignature(video: Locator): Promise<number[] | null> {
  return video.evaluate((v: HTMLVideoElement) => {
    if (v.readyState < 2) return null;
    const c = document.createElement('canvas');
    c.width = 320;
    c.height = 180;
    const g = c.getContext('2d');
    if (!g) return null;
    g.drawImage(v, 0, 0, 320, 180);
    const d = g.getImageData(0, 0, 320, 180).data;
    const out = new Array<number>(32 * 18).fill(0);
    for (let y = 0; y < 180; y++) {
      for (let x = 0; x < 320; x++) {
        const i = (y * 320 + x) * 4;
        const r = d[i] ?? 0;
        const gr = d[i + 1] ?? 0;
        const b = d[i + 2] ?? 0;
        const idx = Math.floor(y / 10) * 32 + Math.floor(x / 10);
        out[idx] = (out[idx] ?? 0) + (0.299 * r + 0.587 * gr + 0.114 * b) / 100;
      }
    }
    return out;
  });
}
