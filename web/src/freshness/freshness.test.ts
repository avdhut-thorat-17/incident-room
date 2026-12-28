import { describe, expect, it } from 'vitest';
import fixtures from '../../../testdata/freshness.json';
import { effective, evaluate, formatAge, type Fresh, type FreshSource } from './freshness';

describe('freshness shared fixtures', () => {
  for (const tc of fixtures.evaluate) {
    it(tc.name, () => {
      expect(evaluate(tc.source as FreshSource, tc.ageMs, tc.linkLost)).toBe(tc.want);
    });
  }

  for (const tc of fixtures.effective) {
    it(`effective(${tc.source}, ${tc.viewerLink}) -> ${tc.want}`, () => {
      expect(effective(tc.source as Fresh, tc.viewerLink as Fresh)).toBe(tc.want);
    });
  }

  it('formats ages cleanly', () => {
    expect(formatAge(null)).toBe('');
    expect(formatAge(4200)).toBe('4 s');
    expect(formatAge(60_000)).toBe('1 m');
    expect(formatAge(75_000)).toBe('1 m 15 s');
  });
});
