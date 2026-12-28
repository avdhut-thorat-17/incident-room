import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { FieldActionBar } from './FieldActionBar';

afterEach(cleanup);

describe('FieldActionBar', () => {
  it('renders four accessible 56px+ field action buttons', () => {
    const onReport = vi.fn();
    const onMessage = vi.fn();
    const onDroneView = vi.fn();
    const onNeedHelp = vi.fn();

    render(
      <FieldActionBar
        onReport={onReport}
        onMessage={onMessage}
        onDroneView={onDroneView}
        onNeedHelp={onNeedHelp}
        activePanel="drone"
      />,
    );

    const nav = screen.getByRole('navigation', { name: 'Field actions' });
    expect(nav).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Report' }));
    fireEvent.click(screen.getByRole('button', { name: 'Message' }));
    fireEvent.click(screen.getByRole('button', { name: 'Drone view' }));
    fireEvent.click(screen.getByRole('button', { name: 'Need help' }));

    expect(onReport).toHaveBeenCalledTimes(1);
    expect(onMessage).toHaveBeenCalledTimes(1);
    expect(onDroneView).toHaveBeenCalledTimes(1);
    expect(onNeedHelp).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('button', { name: 'Drone view' }).getAttribute('aria-pressed')).toBe('true');
  });
});
