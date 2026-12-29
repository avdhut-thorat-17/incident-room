import fs from 'node:fs';
import path from 'node:path';
import type { LedgerEntry } from './ledger.js';

export type Verdict = 'HEALTHY' | 'UNHEALTHY' | 'INCONCLUSIVE';

export interface Finding {
  invariant: string;
  summary: string;
  expected: string;
  observed: string;
  actor?: string;
  flaky?: boolean;
  screenshots?: string[];
  tracePath?: string;
  ledgerExcerpt?: LedgerEntry[];
  replayCommand?: string;
}

export interface RunReport {
  runId: string;
  verdict: Verdict;
  durationMs: number;
  steps: number;
  tokensUsed: number;
  costUsd: number;
  findings: Finding[];
  generatedAt: string;
}

function esc(s: string): string {
  return s
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}

export function renderReportHTML(report: RunReport): string {
  const verdictColor =
    report.verdict === 'HEALTHY' ? '#047857' : report.verdict === 'UNHEALTHY' ? '#b91c1c' : '#b45309';

  const rows = report.findings
    .map(
      (f) => `
    <article class="finding">
      <h3>${esc(f.invariant)}: ${esc(f.summary)}${f.flaky ? ' <span class="badge">FLAKY</span>' : ''}</h3>
      <p><strong>Expected:</strong> ${esc(f.expected)}</p>
      <p><strong>Observed:</strong> ${esc(f.observed)}</p>
      ${f.replayCommand ? `<pre>${esc(f.replayCommand)}</pre>` : ''}
      ${f.ledgerExcerpt ? `<pre>${esc(JSON.stringify(f.ledgerExcerpt, null, 2))}</pre>` : ''}
    </article>`,
    )
    .join('\n');

  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<title>Incident Room QA Report — ${esc(report.runId)}</title>
<style>
  body { font-family: system-ui, sans-serif; max-width: 960px; margin: 24px auto; padding: 0 16px; color: #111; }
  .verdict { display: inline-block; padding: 6px 14px; border-radius: 6px; color: #fff; font-weight: 700; background: ${verdictColor}; }
  .meta { font-size: 13px; color: #444; margin: 12px 0 24px; }
  .finding { border: 1px solid #d4d4d8; border-radius: 8px; padding: 14px; margin-bottom: 14px; }
  .badge { background: #fde68a; color: #92400e; font-size: 11px; padding: 2px 6px; border-radius: 4px; }
  pre { background: #f4f4f5; padding: 10px; border-radius: 6px; overflow-x: auto; font-size: 12px; }
</style>
</head>
<body>
  <h1>Incident Room QA Report</h1>
  <div class="verdict">${esc(report.verdict)}</div>
  <p class="meta">Run: ${esc(report.runId)} · Duration: ${report.durationMs} ms · Steps: ${report.steps} · Tokens: ${report.tokensUsed} · Cost: $${report.costUsd.toFixed(4)} · ${esc(report.generatedAt)}</p>
  ${report.findings.length === 0 ? '<p>All executed checks passed with zero violations.</p>' : rows}
</body>
</html>`;
}

export function writeReport(report: RunReport, baseDir = path.resolve(process.cwd(), 'reports')): string {
  const dir = path.join(baseDir, report.runId);
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, 'report.json'), JSON.stringify(report, null, 2));
  const htmlPath = path.join(dir, 'index.html');
  fs.writeFileSync(htmlPath, renderReportHTML(report));
  return htmlPath;
}
