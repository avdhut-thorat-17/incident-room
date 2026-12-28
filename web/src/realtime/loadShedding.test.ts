import { describe, expect, it } from 'vitest';
import {
  createAdaptiveProfile,
  recordRttSample,
  setManualLow,
  sheddingForMode,
} from './loadShedding';

describe('adaptive load shedding', () => {
  it('enters low mode after 10s of RTT > 1.5s and leaves after 30s of good RTT', () => {
    let s = createAdaptiveProfile();
    expect(s.mode).toBe('normal');

    s = recordRttSample(s, 1_800, 0);
    expect(s.mode).toBe('normal');
    s = recordRttSample(s, 2_000, 9_000);
    expect(s.mode).toBe('normal');
    s = recordRttSample(s, 1_900, 10_000);
    expect(s.mode).toBe('low');

    const low = sheddingForMode(s.mode);
    expect(low.liveVideoAllowed).toBe(false);
    expect(low.fullResImagesAllowed).toBe(false);
    expect(low.telemetryIntervalMs).toBe(5_000);
    expect(low.durableAlwaysOn).toBe(true);

    s = recordRttSample(s, 200, 12_000);
    expect(s.mode).toBe('low');
    s = recordRttSample(s, 200, 41_999);
    expect(s.mode).toBe('low');
    s = recordRttSample(s, 200, 42_000);
    expect(s.mode).toBe('normal');
  });

  it('honours saveData and manual low toggle', () => {
    let s = createAdaptiveProfile({ saveData: true });
    expect(s.mode).toBe('low');
    s = recordRttSample(s, 50, 60_000);
    expect(s.mode).toBe('low');

    let m = createAdaptiveProfile();
    m = setManualLow(m, true);
    expect(m.mode).toBe('low');
    m = recordRttSample(m, 50, 60_000);
    expect(m.mode).toBe('low');
  });
});
