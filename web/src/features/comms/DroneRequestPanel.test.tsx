import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { DroneRequestPanel } from './DroneRequestPanel';

afterEach(cleanup);

describe('DroneRequestPanel', () => {
  it('shows In drone view yes/no and emits create requests', () => {
    const onCreateRequest = vi.fn();
    render(
      <DroneRequestPanel
        requests={[]}
        inDroneView={true}
        activeDroneCallsign="DRN-1"
        canManage={false}
        onCreateRequest={onCreateRequest}
        onUpdateStatus={vi.fn()}
      />,
    );

    expect(screen.getByText(/In drone view: yes \(DRN-1\)/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Look here' }));
    fireEvent.click(screen.getByRole('button', { name: 'Stay on us' }));
    fireEvent.click(screen.getByRole('button', { name: 'Show again' }));

    expect(onCreateRequest).toHaveBeenNthCalledWith(1, 'look_here');
    expect(onCreateRequest).toHaveBeenNthCalledWith(2, 'stay_on_me');
    expect(onCreateRequest).toHaveBeenNthCalledWith(3, 'show_again');
  });

  it('shows In drone view no and lets operators accept/done/decline open requests', () => {
    const onUpdateStatus = vi.fn();
    render(
      <DroneRequestPanel
        requests={[
          {
            id: 'req-1',
            kind: 'look_here',
            status: 'open',
            requesterCallsign: 'F1',
            targetLabel: 'Building C rear',
            updatedAt: '2026-12-28T09:15:00Z',
          },
        ]}
        inDroneView={false}
        canManage={true}
        onCreateRequest={vi.fn()}
        onUpdateStatus={onUpdateStatus}
      />,
    );

    expect(screen.getByText('In drone view: no')).toBeTruthy();
    expect(screen.getByText(/Building C rear/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Accept' }));
    expect(onUpdateStatus).toHaveBeenCalledWith('req-1', 'accepted');
  });
});
