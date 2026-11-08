import { defineConfig } from '@playwright/test'

export default defineConfig({
  testDir: '.',
  testMatch: ['browse.spec.ts', 'libraries.spec.ts'],
  globalSetup: './global-setup.ts',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 30_000,
  reporter: [['list']],
  use: {
    baseURL: 'http://localhost:8750',
    // Playwright's bundled Chromium lacks H.264, so cover.mp4 would not play there.
    channel: 'chrome',
    trace: 'retain-on-failure',
  },
})
