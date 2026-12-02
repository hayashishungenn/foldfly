import {test, expect, type Page} from '@playwright/test';
import {ghostStorageKey} from '../src/game/ghost';

const BASE = 'http://localhost:4175/';

// Go 权威幽灵键：TS helper 提供 catalog signature，世代后缀按 G11 切换
// 参数化为 -f6-a7（硬编码 -f5-a6 会命中已退役世代，断言空转）。
const dartGhostKey = ghostStorageKey('dart', 'distance').replace(/-f\d+-a\d+$/, '-f6-a7');

async function openApp(page: Page, hash = '') {
  await page.addInitScript(() => sessionStorage.setItem('fly-rate', '10'));
  await page.goto(BASE + hash, {waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__wasmReady?: boolean}).__wasmReady === true, null, {timeout: 30000});
  await page.evaluate(() => localStorage.clear());
  await page.reload({waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
}

async function clickCanvas(page: Page, cx: number, cy: number) {
  const canvas = page.locator('#fold');
  await canvas.scrollIntoViewIfNeeded();
  const box = (await canvas.boundingBox())!;
  await canvas.click({position: {x: (cx / 960) * box.width, y: (cy / 600) * box.height}});
}

async function throwAndSettle(page: Page) {
  await page.locator('#throw').click();
  await expect(page.locator('.flight-status')).toContainText('试飞完成', {timeout: 20000});
}

test.describe('G11 wasm 扩展路径', () => {
  test('设计台：两次点击生成折痕，纸外折痕明确拒绝', async ({page}) => {
    await openApp(page);
    await page.locator('#design-start').click();
    await expect(page.locator('#fold')).toBeVisible();
    await clickCanvas(page, 484, 282);
    await clickCanvas(page, 480, 500);
    await expect(page.locator('.section-head p').nth(1)).toContainText('1 道折痕');
    await expect(page.locator('#design-fly')).toBeEnabled();
    await page.locator('#design-guide-h').click();
    await expect(page.locator('.section-head p').nth(1)).toContainText('2 道折痕');
    await clickCanvas(page, 20, 20);
    await clickCanvas(page, 480, 400);
    await expect(page.locator('#design-error')).toContainText('折痕端点必须在纸面范围内');
  });

  test('设计台：分享链接重开恢复折痕并可试飞', async ({page}) => {
    await openApp(page);
    await page.locator('#design-start').click();
    await page.locator('#design-guide-center').click();
    // TS 路径15 parity：单中线折痕无展翼投影、惯量不可算而被试飞检查拦截；
    // 开启折后展翼并加第二道 40% 竖线后 caution 放行。
    await page.locator('#design-open').click();
    await page.locator('#design-snap').click();
    await clickCanvas(page, 449, 71);
    await clickCanvas(page, 449, 492);
    await expect(page.locator('.section-head p').nth(1)).toContainText('2 道折痕');
    await page.locator('#design-share').click();
    const hash = await page.evaluate(() => location.hash);
    expect(hash.startsWith('#design=')).toBe(true);
    await page.goto(BASE + hash, {waitUntil: 'domcontentloaded'});
    await page.reload({waitUntil: 'domcontentloaded'});
    await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'design');
    await expect(page.locator('.section-head p').nth(1)).toContainText('2 道折痕');
    await page.locator('#design-fly').click();
    await expect(page.locator('#throw')).toBeVisible();
  });

  test('机库：保存→刷新→载入→导出/导入，恶意名称只作文本', async ({page}) => {
    await openApp(page);
    await page.locator('#design-start').click();
    await page.locator('#design-guide-center').click();
    // 同上：可试飞的设计需要展翼开 + 第二道折痕（TS 路径15）。
    await page.locator('#design-open').click();
    await page.locator('#design-snap').click();
    await clickCanvas(page, 449, 71);
    await clickCanvas(page, 449, 492);
    await expect(page.locator('.section-head p').nth(1)).toContainText('2 道折痕');
    await page.locator('#design-hangar').click();
    await expect(page.locator('.hangar-panel')).toBeVisible();
    await page.locator('#hangar-save').click();
    await expect(page.locator('.hangar-card')).toHaveCount(1);
    expect(await page.evaluate(() => localStorage.getItem('foldfly-hangar-v2'))).toContain('"version":2');
    await page.reload({waitUntil: 'domcontentloaded'});
    await page.locator('#design-start').click();
    await page.locator('#design-hangar').click();
    await expect(page.locator('.hangar-card')).toHaveCount(1);
    await page.locator('.hangar-card').click();
    await page.locator('#hangar-load').click();
    await expect(page.locator('.section-head p').nth(1)).toContainText('2 道折痕');
    await page.locator('#design-hangar').click();
    await page.locator('#hangar-export').click();
    const exported = await page.locator('#hangar-json').inputValue();
    expect(JSON.parse(exported).formatVersion).toBe(1);
    const malicious = JSON.parse(exported);
    malicious.id = 'plane-malicious';
    malicious.name = '"><img src=x onerror=window.__pwned=1>';
    await page.locator('#hangar-json').fill(JSON.stringify(malicious));
    await page.locator('#hangar-import').click();
    await expect(page.locator('.hangar-card')).toHaveCount(2);
    expect(await page.evaluate(() => (window as unknown as {__pwned?: boolean}).__pwned ?? false)).toBe(false);
    await expect(page.locator('img[onerror]')).toHaveCount(0);
    await expect(page.locator('.hangar-card').filter({hasText: '<img'})).toHaveCount(1);
    await page.locator('#hangar-json').fill(exported);
    await page.locator('#hangar-import').click();
    await expect(page.locator('.hangar-card')).toHaveCount(2);
    await page.locator('#hangar-close').click();
    await page.locator('#design-fly').click();
    await expect(page.locator('#throw')).toBeVisible();
  });

  test('机库：损坏整档隔离原文且保存不覆盖', async ({page}) => {
    await openApp(page);
    await page.evaluate(() => localStorage.setItem('foldfly-hangar-v2', '{broken'));
    await page.reload({waitUntil: 'domcontentloaded'});
    await page.locator('#design-start').click();
    await page.locator('#design-guide-center').click();
    await page.locator('#design-hangar').click();
    await expect(page.locator('.hangar-quarantine')).toContainText('{broken');
    await page.locator('#hangar-save').click();
    const saved = await page.evaluate(() => localStorage.getItem('foldfly-hangar-v2') ?? '');
    expect(saved).toContain('{broken');
    expect(saved).toContain('"version":2');
  });

  test('比赛：两人三回合完整流程与排行榜', async ({page}) => {
    await openApp(page);
    await page.locator('#start').click();
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await page.locator('#mode-comp').click();
    await page.locator('[data-comp-count="2"]').click();
    await page.locator('#comp-start').click();
    for (let i = 0; i < 6; i++) {
      await throwAndSettle(page);
      await expect(page.locator('#comp-next-turn').first()).toBeVisible({timeout: 20000});
      await page.locator('#comp-next-turn').first().click();
      if (await page.locator('#standings').isVisible()) break;
    }
    await expect(page.locator('#standings')).toBeVisible();
    await expect(page.locator('#standings h2')).toHaveText('正式比赛排行榜');
    await expect(page.locator('.standings-table tbody tr')).toHaveCount(2);
  });

  test('比赛：中途退赛后可重新开始', async ({page}) => {
    await openApp(page);
    await page.locator('#start').click();
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await page.locator('#mode-comp').click();
    await page.locator('#comp-start').click();
    await throwAndSettle(page);
    await expect(page.locator('#comp-abort')).toBeVisible();
    await page.locator('#comp-abort').click();
    await expect(page.locator('#comp-start')).toBeVisible();
  });

  test('生涯：损坏存档不会阻塞工坊，恢复存档显示成绩', async ({page}) => {
    await openApp(page);
    await page.addInitScript(() => {
      localStorage.setItem('foldfly-career-v1', JSON.stringify({
        version: 1,
        completed: {'dart-basics': {score: 11.68, finishedAt: '2026-11-30T00:00:00.000Z'}},
      }));
    });
    await page.reload({waitUntil: 'domcontentloaded'});
    await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
    await page.locator('#career-start').click();
    await expect(page.locator('.career-card.done')).toHaveCount(1);
    await expect(page.locator('.career-card.done')).toContainText('11.68');
  });

  test('生涯：挑战投掷写入进度且不写自由幽灵', async ({page}) => {
    await openApp(page);
    const key = dartGhostKey;
    expect(await page.evaluate(k => localStorage.getItem(k), key)).toBeNull();
    await page.locator('#career-start').click();
    await page.locator('[data-career-play="dart-basics"]').click();
    await expect(page.locator('.comp-banner')).toContainText('第一架');
    await page.locator('#throw').click();
    await expect(page.locator('#challenge-result')).toContainText('关卡完成', {timeout: 20000});
    expect(await page.evaluate(k => localStorage.getItem(k), key)).toBeNull();
  });

  test('i18n：英文模式关键页面无中文且刷新保持', async ({page}) => {
    await openApp(page);
    await page.locator('#lang-toggle').click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await expect(page.locator('#archive')).not.toHaveText(/[一-鿿]/);
    await page.locator('#career-start').click();
    await expect(page.locator('.career-grid')).not.toHaveText(/[一-鿿]/);
    await page.reload({waitUntil: 'domcontentloaded'});
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await page.locator('#archive-open').click();
    await expect(page.locator('.records-wall')).not.toHaveText(/[一-鿿]/);
  });

  test('存储异常隔离：读取生涯存档抛错仍可进入工坊', async ({page}) => {
    await page.addInitScript(() => {
      const original = Storage.prototype.getItem;
      Storage.prototype.getItem = function (key: string) {
        if (key === 'foldfly-career-v1') throw new DOMException('storage denied', 'SecurityError');
        return original.call(this, key);
      };
    });
    await page.goto(BASE, {waitUntil: 'domcontentloaded'});
    await expect(page.locator('#title')).toContainText('从一张纸开始', {timeout: 15000});
    await page.locator('#start').click();
    await expect(page.locator('#finish-fold')).toBeVisible();
  });

  test('窄屏：320px 无横向滚动且主要按钮不小于 44px', async ({page}) => {
    await page.setViewportSize({width: 320, height: 700});
    await openApp(page);
    await page.locator('#start').click();
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await page.locator('#throw').click();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
    for (const selector of ['#throw', '#pause-flight', '#lang-toggle']) {
      const box = await page.locator(selector).boundingBox();
      expect(box, selector).not.toBeNull();
      expect(box!.height, selector).toBeGreaterThanOrEqual(44);
    }
  });
});
