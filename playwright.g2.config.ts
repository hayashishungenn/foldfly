import {defineConfig} from '@playwright/test';

// G2 wasm spike uses the Go devserver; the legacy 30-path suite keeps the Vite config.
export default defineConfig({
  testDir: 'e2e-g2',
  timeout: 60000,
  workers: 1,
  use: {
    channel: 'chrome',
    headless: true,
    baseURL: 'http://localhost:4174/',
  },
  webServer: {
    command: 'go run ./cmd/devserver -addr :4174 -root cmd/foldfly/web',
    url: 'http://localhost:4174/',
    reuseExistingServer: true,
    timeout: 120000,
  },
});
