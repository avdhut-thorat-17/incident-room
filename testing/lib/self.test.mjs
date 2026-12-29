import assert from 'node:assert/strict';
import test from 'node:test';
import { loadExpectations } from './expectations.ts';
import { Ledger } from './ledger.ts';
import { renderReportHTML } from './report.ts';

test('expectations.yaml parses required thresholds', () => {
  const exp = loadExpectations();
  assert.equal(exp.freshness_s.telemetry.live, 3);
  assert.equal(exp.freshness_s.video.stale, 5);
  assert.equal(exp.confirm_samples, 3);
  assert.equal(exp.grace_s, 2);
  assert.equal(exp.map_tolerance_m, 30);
});

test('ledger records chronological actions and report escapes untrusted HTML', () => {
  const ledger = new Ledger();
  ledger.record('owner', 'incident.create', { title: 'Test' }, 100);
  ledger.record('police', 'message.send', { text: '<script>alert(1)</script>' }, 200);
  assert.equal(ledger.all().length, 2);
  assert.equal(ledger.byActor('police').length, 1);

  const html = renderReportHTML({
    runId: 'run-1',
    verdict: 'UNHEALTHY',
    durationMs: 1200,
    steps: 2,
    tokensUsed: 0,
    costUsd: 0,
    generatedAt: '2026-12-29T00:00:00Z',
    findings: [
      {
        invariant: 'I6',
        summary: 'Private message <script>xss</script> leaked',
        expected: 'Not visible to police',
        observed: 'Visible on reload',
      },
    ],
  });
  assert.equal(html.includes('<script>'), false);
  assert.equal(html.includes('UNHEALTHY'), true);
});
