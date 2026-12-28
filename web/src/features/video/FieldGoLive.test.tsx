import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { FieldGoLive } from './FieldGoLive';

describe('FieldGoLive', () => {
  it('renders Go live trigger button', () => {
    render(<FieldGoLive incidentId="inc-1" />);
    expect(screen.getByRole('button', { name: 'Go live' })).toBeTruthy();
  });
});
