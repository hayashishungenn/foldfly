import {defineConfig} from '@playwright/test';

// G11 Go wasm application. Kept separate from the legacy Vite/TS suite until go-cutover.
export default defineConfig({
  testDir: 'e2e-g11',
  timeout: 60000,
  workers: 1,
  use: {
    channel: 'chrome',
    headless: true,
    baseURL: 'http://localhost:4175/',
  },
  webServer: {
    command: 'go run ./cmd/devserver -addr :4175 -root cmd/foldflyapp/web',
    url: 'http://localhost:4175/',
    reuseExistingServer: true,
    timeout: 120000,
  },
});
