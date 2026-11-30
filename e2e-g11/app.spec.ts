import {test, expect, type Page} from '@playwright/test';

const BASE = 'http://localhost:4175/';

async function openApp(page: Page, hash = '') {
  await page.addInitScript(() => sessionStorage.setItem('fly-rate', '10'));
  await page.goto(BASE + hash, {waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__wasmReady?: boolean}).__wasmReady === true, null, {timeout: 30000});
  await page.evaluate(() => localStorage.clear());
  await page.reload({waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
}

async function fly(page: Page) {
  await page.locator('#start').click();
  await page.locator('#finish-fold').click();
  await page.locator('#next').click();
  await expect(page.locator('#throw')).toBeVisible();
}

test('G11 核心路径：选纸→折纸→投掷→落地结算', async ({page}) => {
  await openApp(page);
  await page.locator('[data-weight="100"]').click();
  await page.locator('[data-plane="suzanne"]').click();
  await fly(page);
  await page.locator('#wind').fill('-4');
  await page.locator('#wind').dispatchEvent('input');
  await page.locator('#throw').click();
  await expect(page.locator('.flight-status')).toContainText('试飞完成', {timeout: 15000});
  for (let i = 0; i < 3; i++) {
    await expect(page.locator('.results div').nth(i)).toContainText(/[0-9]/);
  }
});

test('G11 暂停与继续不会重复结算', async ({page}) => {
  await openApp(page);
  await fly(page);
  await page.locator('#throw').click();
  await page.locator('#pause-flight').click();
  await expect(page.locator('#pause-flight')).toHaveText('继续飞行');
  await page.locator('#pause-flight').click();
  await expect(page.locator('.flight-status')).toContainText('试飞完成', {timeout: 15000});
});

test('G11 分享链接重开后保留配置并识别可复现', async ({page}) => {
  await openApp(page);
  await fly(page);
  await page.locator('#crosswind').fill('3');
  await page.locator('#crosswind').dispatchEvent('input');
  await page.locator('#throw').click();
  await expect(page.locator('.flight-status')).toContainText('试飞完成', {timeout: 15000});
  await page.locator('#share').click();
  const hash = await page.evaluate(() => location.hash);
  expect(hash.startsWith('#flight=')).toBe(true);
  await page.goto(BASE + hash, {waitUntil: 'domcontentloaded'});
  await page.reload({waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'ready');
  await expect(page.locator('#title')).toContainText('给它一次飞行');
  await expect(page.locator('#crosswind')).toHaveValue('3');
  await expect(page.locator('#ready .shared-result')).toContainText('当前模型可复现');
});

test('G11 语言切换与窄屏基础流程', async ({page}) => {
  await page.setViewportSize({width: 320, height: 640});
  await openApp(page);
  await expect(page.locator('#title')).toContainText('从一张纸开始');
  await page.locator('#lang').click();
  await expect(page.locator('#title')).toHaveText('Start with a single sheet');
  await page.locator('#lang').click();
  await fly(page);
  await expect(page.locator('#throw')).toBeVisible();
});
