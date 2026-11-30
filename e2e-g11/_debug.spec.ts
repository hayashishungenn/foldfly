import {test, expect} from '@playwright/test';

test('G11 wasm 启动即发布应用状态', async ({page}) => {
  await page.goto('http://localhost:4175/', {waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__wasmReady?: boolean}).__wasmReady === true, null, {timeout: 30000});
  await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
  const state = await page.evaluate(() => (window as unknown as {__foldflyApp: Record<string, unknown>}).__foldflyApp);
  expect(state.stage).toBe('paper');
  expect(state.plane).toBe('dart');
  expect(state.language).toBe('zh');
});
