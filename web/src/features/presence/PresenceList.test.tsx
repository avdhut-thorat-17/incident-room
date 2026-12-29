import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { PresenceList, mergeMembers, type PresenceMember } from './PresenceList';

describe('PresenceList and mergeMembers', () => {
  it('does not overwrite known online status when refreshed member omits online', () => {
    const prev: PresenceMember[] = [
      { id: 'p1', displayName: 'Asha', org: 'Fire', role: 'responder', callsign: 'F1', online: true },
      { id: 'p2', displayName: 'Vikram', org: 'Police', role: 'responder', callsign: 'P1', online: false },
    ];
    const next: PresenceMember[] = [
      { id: 'p1', displayName: 'Asha', org: 'Fire', role: 'responder', callsign: 'F1' },
      { id: 'p2', displayName: 'Vikram', org: 'Police', role: 'responder', callsign: 'P1' },
      { id: 'p3', displayName: 'Mira', org: 'Utility', role: 'responder', callsign: 'U1', online: true },
    ];

    const merged = mergeMembers(prev, next);
    expect(merged.find((m) => m.id === 'p1')?.online).toBe(true);
    expect(merged.find((m) => m.id === 'p2')?.online).toBe(false);
    expect(merged.find((m) => m.id === 'p3')?.online).toBe(true);
  });

  it('does not display a member with missing online field as Disconnected', () => {
    render(
      <PresenceList
        viewerLink="live"
        members={[
          { id: 'p1', displayName: 'Asha', org: 'Fire', role: 'responder', callsign: 'F1' },
        ]}
      />,
    );

    expect(screen.queryByText(/Disconnected/i)).toBeNull();
    expect(screen.queryByText(/Connection lost/i)).toBeNull();
  });
});
