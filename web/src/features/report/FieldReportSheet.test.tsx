import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { FieldReportSheet } from './FieldReportSheet';

describe('FieldReportSheet', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('posts the map marker immediately with location and category', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ seq: 5, feature: { callsign: 'H1', label: 'Gas cylinder venting' } }), {
        status: 201,
        headers: { 'Content-Type': 'application/json' },
      }),
    );
    const onReported = vi.fn();

    render(
      <FieldReportSheet
        incidentId="inc-1"
        location={{ lat: 18.52, lon: 73.85 }}
        onReported={onReported}
      />,
    );

    fireEvent.change(screen.getByPlaceholderText(/Short note/i), {
      target: { value: 'Gas cylinder venting' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Send report' }));

    await waitFor(() => expect(onReported).toHaveBeenCalledWith('H1', 'Gas cylinder venting'));
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/incidents/inc-1/features',
      expect.objectContaining({ method: 'POST' }),
    );
  });
});
