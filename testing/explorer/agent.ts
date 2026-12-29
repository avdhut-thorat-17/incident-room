import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium, type Browser } from '@playwright/test';
import { createActor, type ActorHandle, type ActorName } from '../lib/actors.js';
import { loadConfig } from '../lib/config.js';
import { loadExpectations } from '../lib/expectations.js';
import { checkI11RuntimeHealth, checkI8SingleParticipant } from '../lib/invariants.js';
import { observeScreen } from '../lib/observe.js';
import type { Finding } from '../lib/report.js';
import { clearFaults, injectFault, type FaultRequest } from '../lib/world.js';

export interface ExplorerAction {
  actor: ActorName;
  type: 'click' | 'fill' | 'select' | 'reload' | 'wait' | 'fault';
  role?: 'button' | 'tab' | 'textbox' | 'combobox';
  name?: string;
  value?: string;
  why: string;
}

export interface ExplorerRunResult {
  provider: 'gemini' | 'openai-compatible' | 'heuristic';
  model: string;
  steps: number;
  tokensUsed: number;
  costUsd: number;
  actions: ExplorerAction[];
  findings: Finding[];
  actionsPath: string;
}

const MAX_STEPS = Number(process.env.EXPLORER_MAX_STEPS ?? '20');
const SKILL_PATH = path.resolve(path.dirname(fileURLToPath(import.meta.url)), 'skill.md');

function parseActionJSON(raw: string): ExplorerAction | null {
  const match = raw.match(/\{[\s\S]*\}/);
  if (!match) return null;
  try {
    const parsed = JSON.parse(match[0]) as Partial<ExplorerAction>;
    if (!parsed.actor || !parsed.type) return null;
    return {
      actor: parsed.actor,
      type: parsed.type,
      role: parsed.role,
      name: parsed.name,
      value: parsed.value,
      why: parsed.why ?? '',
    };
  } catch {
    return null;
  }
}

/**
 * Calls Google Gemini free tier (default: gemini-2.5-flash) via plain fetch — zero extra SDK deps.
 * Falls back to OpenAI-compatible EXPLORER_BASE_URL, then to a deterministic adversarial walker ($0).
 */
async function chooseAction(
  skillText: string,
  snapshots: Record<string, string>,
  history: ExplorerAction[],
): Promise<{
  action: ExplorerAction;
  provider: ExplorerRunResult['provider'];
  model: string;
  tokens: number;
}> {
  const prompt = [
    skillText,
    '\n## Current ARIA snapshots\n',
    JSON.stringify(snapshots, null, 2).slice(0, 6_000),
    '\n## Recent actions\n',
    JSON.stringify(history.slice(-6)),
    '\nReturn ONLY the JSON action object.',
  ].join('\n');

  const geminiKey = process.env.GEMINI_API_KEY ?? process.env.EXPLORER_API_KEY ?? '';
  const model = process.env.EXPLORER_MODEL ?? 'gemini-2.5-flash';

  if (geminiKey && !process.env.EXPLORER_BASE_URL) {
    try {
      const url = `https://generativelanguage.googleapis.com/v1beta/models/${encodeURIComponent(model)}:generateContent?key=${encodeURIComponent(geminiKey)}`;
      const res = await fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          contents: [{ parts: [{ text: prompt }] }],
          generationConfig: { responseMimeType: 'application/json', temperature: 0.4, maxOutputTokens: 256 },
        }),
      });
      if (res.ok) {
        const data = (await res.json()) as {
          candidates?: Array<{ content?: { parts?: Array<{ text?: string }> } }>;
          usageMetadata?: { totalTokenCount?: number };
        };
        const text = data.candidates?.[0]?.content?.parts?.[0]?.text ?? '';
        const action = parseActionJSON(text);
        if (action) {
          return {
            action,
            provider: 'gemini',
            model,
            tokens: data.usageMetadata?.totalTokenCount ?? 0,
          };
        }
      }
    } catch {
      // fall through cleanly
    }
  }

  const baseUrl = process.env.EXPLORER_BASE_URL ?? '';
  if (baseUrl && geminiKey) {
    try {
      const res = await fetch(`${baseUrl.replace(/\/$/, '')}/chat/completions`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${geminiKey}`,
        },
        body: JSON.stringify({
          model,
          messages: [{ role: 'user', content: prompt }],
          temperature: 0.4,
          max_tokens: 256,
        }),
      });
      if (res.ok) {
        const data = (await res.json()) as {
          choices?: Array<{ message?: { content?: string } }>;
          usage?: { total_tokens?: number };
        };
        const action = parseActionJSON(data.choices?.[0]?.message?.content ?? '');
        if (action) {
          return {
            action,
            provider: 'openai-compatible',
            model,
            tokens: data.usage?.total_tokens ?? 0,
          };
        }
      }
    } catch {
      // fall through cleanly
    }
  }

  // Deterministic adversarial heuristic walker when no API key is configured ($0 tokens).
  const step = history.length;
  const plan: ExplorerAction[] = [
    { actor: 'firefighter', type: 'fill', role: 'textbox', name: 'Message text', value: `exp-order-${Date.now()}`, why: 'Compose urgent message' },
    { actor: 'firefighter', type: 'click', role: 'button', name: 'Send', why: 'Submit message' },
    { actor: 'police', type: 'reload', why: 'Reload mid-session to check persistence & leaks' },
    { actor: 'owner', type: 'click', role: 'tab', name: 'Drone 2', why: 'Switch drone while video arrives' },
    { actor: 'owner', type: 'fault', value: 'socket-kick', why: 'Kick bridge socket during active view' },
    { actor: 'firefighter', type: 'wait', value: '1500', why: 'Let freshness timers decay' },
  ];
  return {
    action: plan[step % plan.length]!,
    provider: 'heuristic',
    model: 'deterministic-adversarial-v1',
    tokens: 0,
  };
}

export async function executeExplorerAction(
  action: ExplorerAction,
  actors: Record<string, ActorHandle>,
  cfg: ReturnType<typeof loadConfig>,
  ledger: { record: (actor: string, action: string, args: Record<string, unknown>) => void },
): Promise<void> {
  const actor = actors[action.actor];
  if (!actor) return;
  ledger.record(action.actor, `explorer.${action.type}`, { ...action });

  switch (action.type) {
    case 'reload':
      await actor.page.reload({ waitUntil: 'domcontentloaded' });
      await actor.page.getByRole('log', { name: 'Messages' }).waitFor({ timeout: 10_000 }).catch(() => undefined);
      break;
    case 'wait':
      await actor.page.waitForTimeout(Math.min(5_000, Number(action.value ?? '1000') || 1000));
      break;
    case 'fault':
      if (action.value) {
        await injectFault(cfg, ledger as never, { kind: action.value as FaultRequest['kind'], seconds: 5 }).catch(() => undefined);
      }
      break;
    case 'click':
      if (action.role && action.name) {
        await actor.page.getByRole(action.role, { name: action.name }).first().click({ timeout: 3_000 }).catch(() => undefined);
      }
      break;
    case 'fill':
      if (action.role && action.name && typeof action.value === 'string') {
        await actor.page.getByRole(action.role, { name: action.name }).first().fill(action.value, { timeout: 3_000 }).catch(() => undefined);
      }
      break;
    case 'select':
      if (action.role && action.name && typeof action.value === 'string') {
        await actor.page.getByRole(action.role, { name: action.name }).first().selectOption(action.value, { timeout: 3_000 }).catch(() => undefined);
      }
      break;
  }
}

export async function runExplorer(joinUrl: string, outDir = path.resolve(process.cwd(), 'reports', 'explorer')): Promise<ExplorerRunResult> {
  const cfg = loadConfig();
  loadExpectations();
  const skillText = fs.readFileSync(SKILL_PATH, 'utf8');
  fs.mkdirSync(outDir, { recursive: true });

  const browser: Browser = await chromium.launch({ channel: 'chrome', headless: true });
  const actors: Record<string, ActorHandle> = {
    owner: await createActor(browser, 'owner'),
    firefighter: await createActor(browser, 'firefighter'),
    police: await createActor(browser, 'police'),
    lateJoiner: await createActor(browser, 'lateJoiner'),
  };

  const actions: ExplorerAction[] = [];
  const findings: Finding[] = [];
  const dummyLedger = { record: () => undefined };
  let totalTokens = 0;
  let provider: ExplorerRunResult['provider'] = 'heuristic';
  let model = 'deterministic-adversarial-v1';

  try {
    for (const [name, handle] of Object.entries(actors)) {
      await handle.page.goto(joinUrl);
      await handle.page.getByLabel(/name/i).fill(`Exp-${name}`);
      await handle.page.getByLabel(/org/i).fill(name === 'police' ? 'Police' : 'Fire');
      await handle.page.getByRole('button', { name: /join/i }).click();
      await handle.page.getByRole('log', { name: 'Messages' }).waitFor({ timeout: 10_000 });
    }

    for (let step = 0; step < MAX_STEPS; step++) {
      const snapshots: Record<string, string> = {};
      for (const [name, handle] of Object.entries(actors)) {
        snapshots[name] = (await handle.page.locator('body').ariaSnapshot()).slice(0, 1_500);
      }

      const pick = await chooseAction(skillText, snapshots, actions);
      provider = pick.provider;
      model = pick.model;
      totalTokens += pick.tokens;
      actions.push(pick.action);

      await executeExplorerAction(pick.action, actors, cfg, dummyLedger);

      // Deterministic invariant judge runs after every single step (§6).
      for (const [name, handle] of Object.entries(actors)) {
        const obs = await observeScreen(handle.page, name);
        const dup = checkI8SingleParticipant(`Exp-${name}`, obs.participants);
        if (dup) findings.push(dup);
        const rt = checkI11RuntimeHealth(
          name,
          handle.pageErrors,
          handle.httpResponses.filter((r) => r.status >= 500),
        );
        if (rt) findings.push(rt);
      }
      if (findings.length > 0) break;
    }
  } finally {
    await clearFaults(cfg, dummyLedger as never).catch(() => undefined);
    await Promise.all(Object.values(actors).map((a) => a.close()));
    await browser.close();
  }

  const actionsPath = path.join(outDir, 'actions.json');
  fs.writeFileSync(actionsPath, JSON.stringify({ provider, model, totalTokens, actions, findings }, null, 2));

  return {
    provider,
    model,
    steps: actions.length,
    tokensUsed: totalTokens,
    // Gemini 2.5 Flash free tier = $0.00; paid reference kept minimal in report metadata.
    costUsd: 0,
    actions,
    findings,
    actionsPath,
  };
}
