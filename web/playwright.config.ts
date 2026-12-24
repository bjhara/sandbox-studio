import { defineConfig } from '@playwright/test'

const port = 7499
export default defineConfig({
  testDir: 'e2e',
  // The tests share one simulated account, so they run in order.
  workers: 1,
  timeout: 20_000,
  use: { actionTimeout: 5_000, baseURL: `http://127.0.0.1:${port}`, viewport: { width: 1280, height: 900 }, trace: 'retain-on-failure' },
  webServer: { command: `bash e2e/start.sh ${port}`, port, reuseExistingServer: false, gracefulShutdown: { signal: 'SIGTERM', timeout: 3000 } },
})
