import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReviewTimeline } from './ReviewTimeline';

afterEach(cleanup);

describe('ReviewTimeline', () => {
  it('shows dual timestamps when delayed >5s and supports View as and scrubber', () => {
    const onViewAsChange = vi.fn();
    const onScrub = vi.fn();
    render(
      <ReviewTimeline
        viewAs=""
        cursorIndex={1}
        onViewAsChange={onViewAsChange}
        onScrub={onScrub}
        participants={[{ id: 'p1', callsign: 'F1', displayName: 'Priya' }]}
        events={[
          {
            seq: 1,
            id: 'e1',
            type: 'incident.started',
            occurredAt: '2026-12-28T02:14:00Z',
            recordedAt: '2026-12-28T02:14:01Z',
            dualTimestamp: false,
            delaySeconds: 1,
            body: '{}',
          },
          {
            seq: 2,
            id: 'e2',
            type: 'message.sent',
            actorCallsign: 'F1',
            actorOrg: 'Fire',
            occurredAt: '2026-12-28T02:14:10Z',
            recordedAt: '2026-12-28T02:16:55Z',
            dualTimestamp: true,
            delaySeconds: 165,
            body: '{}',
          },
        ]}
      />,
    );

    expect(screen.getByText(/sent 2026-12-28T02:14:10Z · received 2026-12-28T02:16:55Z \(\+165s\)/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText('View as'), { target: { value: 'p1' } });
    expect(onViewAsChange).toHaveBeenCalledWith('p1');
    fireEvent.change(screen.getByLabelText('Replay scrubber'), { target: { value: '0' } });
    expect(onScrub).toHaveBeenCalledWith(0);
  });
});
