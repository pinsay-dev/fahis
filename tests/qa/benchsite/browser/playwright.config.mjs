// qa's browser checks of the benchmark site (SPEC 2026-12-05-fahis-benchmark-pages).
// Local (default): serves the repo's docs/ on 127.0.0.1:8779 and tests the committed pages.
// Live: QA_BASE_URL=https://pinsay-dev.github.io/fahis/ npx playwright test
// Screenshots only when QA_EVIDENCE is set (a directory). Network checks: QA_NET=1 (links), QA_LIVE=1 (published site).
import { defineConfig } from '@playwright/test';

const live = process.env.QA_BASE_URL;
const port = 8779;

export default defineConfig({
  testDir: '.',
  testMatch: /.*\.spec\.mjs$/,
  timeout: 60_000,
  workers: 2,
  reporter: [['list']],
  use: {
    baseURL: live || `http://127.0.0.1:${port}/`,
    browserName: 'chromium',
    locale: 'en-US',
    trace: 'retain-on-failure',
  },
  webServer: live
    ? undefined
    : {
        command: `python3 -m http.server ${port} --bind 127.0.0.1 -d ../../../../docs`,
        url: `http://127.0.0.1:${port}/`,
        reuseExistingServer: false,
        timeout: 20_000,
      },
});
