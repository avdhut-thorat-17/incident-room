import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { App } from './App';

describe('App', () => {
  it('renders heading and safety disclaimer', () => {
    render(<App />);
    expect(screen.getByRole('heading', { name: 'Incident Room' })).toBeTruthy();
    expect(screen.getByText(/Not a safety-certified system/i)).toBeTruthy();
  });
});
