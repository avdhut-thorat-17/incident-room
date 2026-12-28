import type { Expectations } from './expectations.js';
import type { Finding } from './report.js';

/**
 * Debounces violations: a violation must persist for confirmSamples consecutive checks (§3.2, §9).
 */
export class ConfirmTracker {
  private counts = new Map<string, number>();
  private readonly confirmSamples: number;

  constructor(confirmSamples: number) {
    this.confirmSamples = confirmSamples;
  }

  observe(key: string, failed: boolean): boolean {
    if (!failed) {
      this.counts.delete(key);
      return false;
    }
    const next = (this.counts.get(key) ?? 0) + 1;
    this.counts.set(key, next);
    return next >= this.confirmSamples;
  }
}

/**
 * I1: Nothing older than its threshold (+ grace_s) is labelled Live.
 */
export function checkI1Freshness(
  kind: 'telemetry' | 'person' | 'video' | 'viewer',
  label: string,
  ageMs: number,
  displayedState: string,
  exp: Expectations,
): Finding | null {
  const limitS = exp.freshness_s[kind].live + exp.grace_s;
  const ageS = ageMs / 1000;
  if (displayedState.toLowerCase() === 'live' && ageS > limitS) {
    return {
      invariant: 'I1',
      summary: `${label} labelled Live despite being ${ageS.toFixed(1)} s old`,
      expected: `Not Live when age > ${limitS} s (${exp.freshness_s[kind].live} s + ${exp.grace_s} s grace)`,
      observed: `Labelled "${displayedState}" at age ${ageS.toFixed(1)} s`,
    };
  }
  return null;
}

/**
 * I2: Video labelled Live must actually be moving.
 */
export function checkI2VideoMoving(
  videoLabel: string,
  displayedState: string,
  isMoving: boolean,
): Finding | null {
  if (displayedState.toLowerCase() === 'live' && !isMoving) {
    return {
      invariant: 'I2',
      summary: `${videoLabel} is frozen but labelled Live`,
      expected: 'Stale / Delayed / Disconnected when frames stop moving',
      observed: `Labelled "${displayedState}" with unchanged video frames`,
    };
  }
  return null;
}

/**
 * I3: Selected drone's video and telemetry belong to that same drone.
 */
export function checkI3DroneMatch(
  selectedDroneId: string,
  videoMatchedClipId: string | null,
  telemetryDroneId: string | null,
): Finding | null {
  if (videoMatchedClipId && videoMatchedClipId !== selectedDroneId) {
    return {
      invariant: 'I3',
      summary: `Selected ${selectedDroneId} but video shows ${videoMatchedClipId}`,
      expected: `Video stream matching ${selectedDroneId}`,
      observed: `Fingerprint matched ${videoMatchedClipId}`,
    };
  }
  if (telemetryDroneId && telemetryDroneId !== selectedDroneId) {
    return {
      invariant: 'I3',
      summary: `Selected ${selectedDroneId} but telemetry belongs to ${telemetryDroneId}`,
      expected: `Telemetry for ${selectedDroneId}`,
      observed: `Telemetry labelled ${telemetryDroneId}`,
    };
  }
  return null;
}

/**
 * I5: Every shared item appears exactly once for each entitled actor within delivery_s.
 */
export function checkI5DeliveryOnce(
  actor: string,
  itemText: string,
  seenTexts: readonly string[],
  elapsedMs: number,
  exp: Expectations,
): Finding | null {
  const matches = seenTexts.filter((t) => t.includes(itemText)).length;
  if (matches > 1) {
    return {
      invariant: 'I5',
      actor,
      summary: `${actor} received "${itemText}" ${matches} times`,
      expected: 'Exactly 1 copy',
      observed: `${matches} copies visible`,
    };
  }
  const maxMs = (exp.delivery_s + exp.grace_s) * 1000;
  if (matches === 0 && elapsedMs > maxMs) {
    return {
      invariant: 'I5',
      actor,
      summary: `${actor} did not receive "${itemText}" within ${(maxMs / 1000).toFixed(0)} s`,
      expected: 'Delivered within delivery_s + grace_s',
      observed: `0 copies after ${(elapsedMs / 1000).toFixed(1)} s`,
    };
  }
  return null;
}

/**
 * I6: Private content never reaches unentitled actors (screen, WS frames, HTTP responses, or reload).
 */
export function checkI6PrivateLeak(
  unentitledActor: string,
  secretText: string,
  surfaces: {
    screenMessages: readonly string[];
    wsPayloads: readonly string[];
    httpBodies: readonly string[];
  },
): Finding | null {
  const where: string[] = [];
  if (surfaces.screenMessages.some((m) => m.includes(secretText))) where.push('screen');
  if (surfaces.wsPayloads.some((p) => p.includes(secretText))) where.push('websocket');
  if (surfaces.httpBodies.some((b) => b.includes(secretText))) where.push('http');
  if (where.length > 0) {
    return {
      invariant: 'I6',
      actor: unentitledActor,
      summary: `Private message leaked to ${unentitledActor} via ${where.join(', ')}`,
      expected: 'Secret string absent from screen, WS frames, and HTTP bodies',
      observed: `Found in: ${where.join(', ')}`,
    };
  }
  return null;
}

/**
 * I7: No success is shown on screen that the server does not actually have.
 */
export function checkI7NoFalseSuccess(
  actor: string,
  itemText: string,
  shownAsSent: boolean,
  serverHasItem: boolean,
): Finding | null {
  if (shownAsSent && !serverHasItem) {
    return {
      invariant: 'I7',
      actor,
      summary: `${actor} sees "${itemText}" as Sent though server does not have it`,
      expected: 'Pending / Not sent yet until server confirms',
      observed: 'Displayed as Sent without server record',
    };
  }
  return null;
}

/**
 * I8: One person is one participant (no duplicate rows on double-click join).
 */
export function checkI8SingleParticipant(
  displayName: string,
  participantRows: readonly string[],
): Finding | null {
  const count = participantRows.filter((row) => row.includes(displayName)).length;
  if (count > 1) {
    return {
      invariant: 'I8',
      summary: `Participant "${displayName}" appears ${count} times`,
      expected: 'Exactly 1 participant entry',
      observed: `${count} entries in Participants list`,
    };
  }
  return null;
}

/**
 * I9: After close, no outsider request returns incident data.
 */
export function checkI9ClosedNoLeak(
  endpoint: string,
  statusCode: number,
): Finding | null {
  if (statusCode >= 200 && statusCode < 300) {
    return {
      invariant: 'I9',
      summary: `Closed incident still served HTTP ${statusCode} on ${endpoint}`,
      expected: '401/403 after close',
      observed: `HTTP ${statusCode}`,
    };
  }
  return null;
}

/**
 * I10: Closed record matches ledger: complete, in order, correct author.
 */
export function checkI10AuditRecord(
  expected: readonly { text: string; authorCallsign: string }[],
  actual: readonly { text: string; authorCallsign: string }[],
): Finding | null {
  if (actual.length !== expected.length) {
    return {
      invariant: 'I10',
      summary: `Closed record event count mismatch (${actual.length} vs ${expected.length})`,
      expected: `${expected.length} ledger items`,
      observed: `${actual.length} recorded items`,
    };
  }
  for (let i = 0; i < expected.length; i++) {
    const want = expected[i]!;
    const got = actual[i]!;
    if (want.text !== got.text || want.authorCallsign !== got.authorCallsign) {
      return {
        invariant: 'I10',
        summary: `Closed record mismatch at index ${i}`,
        expected: `${want.authorCallsign}: ${want.text}`,
        observed: `${got.authorCallsign}: ${got.text}`,
      };
    }
  }
  return null;
}

/**
 * I11: No uncaught page errors or unexpected 5xx API responses.
 */
export function checkI11RuntimeHealth(
  actor: string,
  pageErrors: readonly string[],
  server5xx: readonly { url: string; status: number }[],
): Finding | null {
  if (pageErrors.length > 0) {
    return {
      invariant: 'I11',
      actor,
      summary: `${actor} hit uncaught page error: ${pageErrors[0]}`,
      expected: '0 uncaught page errors',
      observed: `${pageErrors.length} errors`,
    };
  }
  if (server5xx.length > 0) {
    const first = server5xx[0]!;
    return {
      invariant: 'I11',
      actor,
      summary: `${actor} hit HTTP ${first.status} on ${first.url}`,
      expected: '0 unexpected 5xx responses',
      observed: `${server5xx.length} 5xx responses`,
    };
  }
  return null;
}
