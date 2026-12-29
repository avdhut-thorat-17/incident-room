import { describe, expect, it } from 'vitest';
import { evaluateWhepFreshness } from './WhepDroneVideo';

describe('evaluateWhepFreshness', () => {
  it('marks <10 fps over 3s (e.g. 3 fps stutter) as delayed', () => {
    const now = 20_000;
    const frames = [17_200, 17_550, 17_900, 18_250, 18_600, 18_950, 19_300, 19_650, 19_900]; // 3 fps
    const res = evaluateWhepFreshness({
      hasUrl: true,
      whepState: 'playing',
      lastFrameAt: 19_900,
      connectedAt: 15_000,
      frameTimestamps: frames,
      now,
    });
    expect(res.state).toBe('delayed');
    expect(res.fps).toBeLessThan(10);
  });

  it('marks no new frame for >5s as stale and reconnect without new frame as disconnected', () => {
    const stale = evaluateWhepFreshness({
      hasUrl: true,
      whepState: 'playing',
      lastFrameAt: 10_000,
      connectedAt: 5_000,
      frameTimestamps: [],
      now: 16_000,
    });
    expect(stale.state).toBe('stale');

    // Reconnect happened at 19_000, last frame was before reconnect at 18_500 -> NOT live.
    const reconnected = evaluateWhepFreshness({
      hasUrl: true,
      whepState: 'playing',
      lastFrameAt: 18_500,
      connectedAt: 19_000,
      frameTimestamps: [],
      now: 19_500,
    });
    expect(reconnected.state).toBe('disconnected');
  });

  it('marks >=10 fps fresh frames as live', () => {
    const now = 20_000;
    const frames: number[] = [];
    for (let t = 17_050; t <= 19_950; t += 100) frames.push(t); // 10 fps (30 frames / 3s)
    const res = evaluateWhepFreshness({
      hasUrl: true,
      whepState: 'playing',
      lastFrameAt: 19_950,
      connectedAt: 15_000,
      frameTimestamps: frames,
      now,
    });
    expect(res.state).toBe('live');
  });
});
