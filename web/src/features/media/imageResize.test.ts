import { describe, expect, it } from 'vitest';
import { fitWithinMaxEdge, MAX_IMAGE_EDGE_PX, THUMB_EDGE_PX } from './imageResize';

describe('fitWithinMaxEdge', () => {
  it('scales landscape photos down to 1600 px max edge', () => {
    expect(fitWithinMaxEdge(4000, 2000, MAX_IMAGE_EDGE_PX)).toEqual({ width: 1600, height: 800 });
  });

  it('scales portrait thumbnails to 320 px max edge', () => {
    expect(fitWithinMaxEdge(1000, 2000, THUMB_EDGE_PX)).toEqual({ width: 160, height: 320 });
  });

  it('does not upscale small images', () => {
    expect(fitWithinMaxEdge(800, 600, MAX_IMAGE_EDGE_PX)).toEqual({ width: 800, height: 600 });
  });
});
