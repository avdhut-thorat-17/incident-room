import { defineConfig } from '@playwright/test';

/**
 * Part 2 testing harness configuration (docs/TESTING_GUIDE.md §2.6, §3).
 * Uses host Google Chrome for H.264 WHEP decoding, 1 worker (kit faults are global),
 * traces on every context, and blocks SWs except in explicit offline specs.
 */
export default defineConfig({
  testDir: './scenarios',
  workers: 1,
  retries: 1, // pass-on-rerun is surfaced as flaky, never hidden (§9)
  timeout: 90_000,
  expect: {
    timeout: 10_000,
  },
  use: {
    channel: 'chrome',
    serviceWorkers: 'block',
    trace: 'on',
    screenshot: 'only-on-failure',
    video: 'off',
  },
  reporter: [
    ['list'],
    ['html', { outputFolder: 'reports/playwright-html', open: 'never' }],
    ['json', { outputFile: 'reports/playwright-results.json' }],
  ],
});
