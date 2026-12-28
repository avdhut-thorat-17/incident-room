import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { VideoFreshnessOverlay } from './DroneVideoView';

describe('VideoFreshnessOverlay', () => {
  it('hides overlay when video is live', () => {
    const { container } = render(<VideoFreshnessOverlay state="live" ageMs={400} />);
    expect(container.firstChild).toBeNull();
  });

  it('shows dimmed frozen/stale overlay with age when video stalls >5s', () => {
    render(<VideoFreshnessOverlay state="stale" ageMs={6200} />);
    expect(screen.getByText('Frozen / Stale video')).toBeTruthy();
    expect(screen.getByText('6 s')).toBeTruthy();
  });
});
