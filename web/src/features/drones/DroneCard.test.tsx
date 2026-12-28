import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { DroneCard } from './DroneCard';

describe('DroneCard', () => {
  it('renders unknown telemetry fields generically and missing core blocks as unavailable', () => {
    render(
      <DroneCard
        name="Dock 1 · M30T"
        externalId="sim-a"
        descriptors={[{ key: 'wind_ms', label: 'Wind', unit: 'm/s', kind: 'number' }]}
        telemetry={{
          core: { battery: { pct: 42 } },
          fields: { wind_ms: 4.2, mystery_gas_ppm: 19 },
          fieldAgesMs: { battery: 1000, wind_ms: 1000, mystery_gas_ppm: 12000 },
        }}
        overallAgeMs={1000}
        linkLost={false}
        viewerLink="live"
        warnings={[{ code: 'LOW_BATTERY', severity: 'critical', etaSeconds: 90, message: 'Returning' }]}
      />,
    );

    // Unknown field appears with raw key and independent stale state (>10s).
    expect(screen.getByText('mystery_gas_ppm')).toBeTruthy();
    expect(screen.getByText('19')).toBeTruthy();
    expect(screen.getByText('Stale')).toBeTruthy();

    // Missing core blocks show Unavailable.
    expect(screen.getAllByText('Unavailable').length).toBeGreaterThanOrEqual(2);

    // Low battery countdown banner.
    expect(screen.getByText(/view ends in about 90 s/i)).toBeTruthy();
  });
});
