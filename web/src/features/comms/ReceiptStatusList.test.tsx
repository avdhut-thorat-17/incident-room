import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { ReceiptStatusList } from './ReceiptStatusList';

describe('ReceiptStatusList', () => {
  it('labels delivered honestly and displays quick-reply ack response', () => {
    render(
      <ReceiptStatusList
        recipients={[
          {
            participantId: 'p1',
            callsign: 'F1',
            displayName: 'Priya',
            connectionState: 'live',
            deliveredAt: '2026-12-28T00:00:01Z',
            ackedAt: '2026-12-28T00:00:05Z',
            ackResponse: 'Copy',
          },
          {
            participantId: 'p2',
            callsign: 'P1',
            displayName: 'Sam',
            connectionState: 'disconnected',
          },
        ]}
      />,
    );
    expect(screen.getByText(/device received it/i)).toBeTruthy();
    expect(screen.getByText(/Acknowledged · Copy/)).toBeTruthy();
    expect(screen.getByText(/Not delivered yet/)).toBeTruthy();
  });
});
