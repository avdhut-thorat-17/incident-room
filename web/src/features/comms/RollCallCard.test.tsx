import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { RollCallCard } from './RollCallCard';

afterEach(cleanup);

describe('RollCallCard', () => {
  it('lets the responder tap OK and lists non-responders with last position and freshness', () => {
    const onAnswer = vi.fn();
    render(
      <RollCallCard
        rollcallId="rc-1"
        message="All crews check in after Tank B flare."
        selfParticipantId="p1"
        onAnswer={onAnswer}
        participants={[
          {
            participantId: 'p1',
            callsign: 'F1',
            displayName: 'Priya',
            connectionState: 'live',
            positionState: 'live',
            lastLat: 18.52041,
            lastLon: 73.85672,
          },
          {
            participantId: 'p2',
            callsign: 'F2',
            displayName: 'Arjun',
            connectionState: 'stale',
            positionState: 'stale',
            lastLat: 18.52105,
            lastLon: 73.85712,
          },
          {
            participantId: 'p3',
            callsign: 'P1',
            displayName: 'Sam',
            connectionState: 'live',
            response: 'OK',
            respondedAt: '2026-12-28T09:10:00Z',
          },
        ]}
      />,
    );

    expect(screen.getByText('1/3 OK')).toBeTruthy();
    expect(screen.getByText('Not answered (2)')).toBeTruthy();
    expect(screen.getByText(/18\.52105, 73\.85712/)).toBeTruthy();
    expect(screen.getByText('Answered (1)')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'OK' }));
    expect(onAnswer).toHaveBeenCalledWith('rc-1', 'OK');
  });

  it('hides OK button once self has already answered', () => {
    render(
      <RollCallCard
        rollcallId="rc-2"
        message="Headcount check."
        selfParticipantId="p1"
        onAnswer={vi.fn()}
        participants={[
          {
            participantId: 'p1',
            callsign: 'F1',
            displayName: 'Priya',
            connectionState: 'live',
            response: 'OK',
          },
        ]}
      />,
    );

    expect(screen.queryByRole('button', { name: 'OK' })).toBeNull();
    expect(screen.getByText(/You answered: OK/)).toBeTruthy();
  });
});
