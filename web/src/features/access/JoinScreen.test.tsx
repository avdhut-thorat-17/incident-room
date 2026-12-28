import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { JoinScreen } from './JoinScreen';

describe('JoinScreen', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('submits token, name, and org to /api/v1/join', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          incident: {
            id: 'inc-1',
            title: 'Warehouse Fire',
            kind: 'fire',
            siteId: 'site-1',
            status: 'active',
            startedAt: '2026-12-28T00:00:00Z',
          },
          participant: {
            id: 'p-1',
            displayName: 'Priya',
            org: 'Fire',
            role: 'responder',
            callsign: 'F1',
            joinedAt: '2026-12-28T00:01:00Z',
          },
          rejoined: false,
        }),
        { status: 201, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    const onJoined = vi.fn();

    render(<JoinScreen token="secret-token" onJoined={onJoined} />);
    fireEvent.change(screen.getByLabelText('Your name'), { target: { value: 'Priya' } });
    fireEvent.change(screen.getByLabelText('Organisation'), { target: { value: 'Fire' } });
    fireEvent.click(screen.getByRole('button', { name: 'Join incident' }));

    await waitFor(() => expect(onJoined).toHaveBeenCalledTimes(1));
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/join',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ token: 'secret-token', name: 'Priya', org: 'Fire' }),
      }),
    );
  });
});
