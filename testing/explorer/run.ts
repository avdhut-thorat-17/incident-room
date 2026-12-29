import path from 'node:path';
import { loadConfig } from '../lib/config.js';
import { runExplorer } from './agent.js';
import { replayToConfirm } from './replay.js';

async function main() {
  const cfg = loadConfig();
  if (!cfg.operatorKey) {
    console.error('OPERATOR_KEY is required');
    process.exit(1);
  }
  const createRes = await fetch(`${cfg.apiUrl}/api/v1/incidents`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${cfg.operatorKey}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ title: 'Explorer Run', kind: 'fire', siteId: 'site-hinjewadi' }),
  });
  if (!createRes.ok) {
    console.error(`Failed to create incident: ${createRes.status}`);
    process.exit(1);
  }
  const created = (await createRes.json()) as { incident: { id: string } };
  const ownerCookie = createRes.headers.getSetCookie().join('; ');

  const invRes = await fetch(`${cfg.apiUrl}/api/v1/incidents/${created.incident.id}/invites`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Cookie: ownerCookie },
    body: JSON.stringify({ role: 'responder' }),
  });
  const inv = (await invRes.json()) as { link: string };
  const fragment = inv.link.split('#')[1];
  const joinUrl = `${cfg.appUrl}/j#${fragment}`;

  const outDir = path.resolve(process.cwd(), 'reports', 'explorer');
  const res = await runExplorer(joinUrl, outDir);
  console.log(JSON.stringify({
    provider: res.provider,
    model: res.model,
    steps: res.steps,
    tokensUsed: res.tokensUsed,
    costUsd: res.costUsd,
    findingsCount: res.findings.length,
    findings: res.findings,
    actionsPath: res.actionsPath,
  }, null, 2));

  if (res.findings.length > 0) {
    const confirm = await replayToConfirm(joinUrl, res.actionsPath);
    console.log(JSON.stringify({ replayConfirm: confirm }, null, 2));
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
