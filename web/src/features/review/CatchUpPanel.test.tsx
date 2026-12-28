import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { CatchUpPanel } from './CatchUpPanel';

afterEach(cleanup);

describe('CatchUpPanel', () => {
  it('renders rule-based catch-up summary with active zones, counts, and recent key events', () => {
    render(
      <CatchUpPanel
        summary={{
          title: 'Warehouse B Fire',
          status: 'active',
          durationSeconds: 185,
          activeFeatures: [{ id: 'f1', callsign: 'Z1', kind: 'no_go', label: 'East Wall', version: 2 }],
          openOrders: [{ seq: 2, id: 'o1', recordedAt: '2026-12-28T09:00:00Z', body: '{}' }],
          openRequests: [{ id: 'r1', kind: 'look_here', status: 'open' }],
          lastKeyEvents: [{ seq: 5, id: 'e5', type: 'feature.updated', recordedAt: '2026-12-28T09:02:00Z' }],
          participants: [{ id: 'p1', callsign: 'IC1', displayName: 'Asha', org: 'Fire', role: 'owner' }],
        }}
      />,
    );

    expect(screen.getByText('Warehouse B Fire')).toBeTruthy();
    expect(screen.getByText(/active · 3m 05s/i)).toBeTruthy();
    expect(screen.getByText(/Z1 · East Wall/)).toBeTruthy();
    expect(screen.getByText('1 / 1')).toBeTruthy();
    expect(screen.getByText(/#5 feature\.updated/)).toBeTruthy();
  });
});
