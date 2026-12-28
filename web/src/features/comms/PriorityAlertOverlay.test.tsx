import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { PriorityAlertOverlay, QUICK_REPLIES } from './PriorityAlertOverlay';

describe('PriorityAlertOverlay', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('renders nothing when there is no active alert', () => {
    const { container } = render(<PriorityAlertOverlay alert={null} onReply={vi.fn()} />);
    expect(container.firstChild).toBeNull();
  });

  it('shows urgent order with one-tap quick replies and repeats vibration every 15s', () => {
    vi.useFakeTimers();
    const vibrate = vi.fn(() => true);
    Object.defineProperty(navigator, 'vibrate', { value: vibrate, configurable: true });

    const onReply = vi.fn();
    render(
      <PriorityAlertOverlay
        alert={{
          id: 'ev-1',
          kind: 'order',
          title: 'Evacuate North Gate',
          text: 'Move back to Staging A immediately.',
          senderCallsign: 'IC1',
          occurredAt: '2026-12-28T09:00:00Z',
        }}
        onReply={onReply}
        enableSound={false}
      />,
    );

    expect(screen.getByRole('alertdialog')).toBeTruthy();
    expect(screen.getByText('PRIORITY ORDER')).toBeTruthy();
    expect(screen.getByText('Evacuate North Gate')).toBeTruthy();
    expect(vibrate).toHaveBeenCalledTimes(1);

    vi.advanceTimersByTime(15_000);
    expect(vibrate).toHaveBeenCalledTimes(2);

    for (const label of QUICK_REPLIES) {
      expect(screen.getByRole('button', { name: label })).toBeTruthy();
    }

    fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
    expect(onReply).toHaveBeenCalledWith('ev-1', 'Copy');
  });

  it('renders help alerts with NEED HELP badge', () => {
    render(
      <PriorityAlertOverlay
        alert={{
          id: 'ev-2',
          kind: 'help',
          title: 'Need help',
          text: 'Injured responder near Tank B.',
          senderCallsign: 'F2',
          occurredAt: '2026-12-28T09:05:00Z',
        }}
        onReply={vi.fn()}
        enableSound={false}
        enableVibrate={false}
      />,
    );

    expect(screen.getByText('NEED HELP')).toBeTruthy();
    expect(screen.getByText('F2')).toBeTruthy();
  });
});
