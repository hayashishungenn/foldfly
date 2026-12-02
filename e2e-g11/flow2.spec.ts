import {test, expect, type Page} from '@playwright/test';
import {ghostStorageKey} from '../src/game/ghost';

const BASE = 'http://localhost:4175/';

// Go 权威幽灵键：TS helper 提供 catalog signature，世代后缀按 G11 切换
// 参数化为 -f6-a7（无 signature 的旧硬编码键精确匹配恒 miss，预置空转）。
const dartGhostKey = ghostStorageKey('dart', 'distance').replace(/-f\d+-a\d+$/, '-f6-a7');

async function openApp(page: Page, hash = '') {
  await page.addInitScript(() => sessionStorage.setItem('fly-rate', '10'));
  await page.goto(BASE + hash, {waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__wasmReady?: boolean}).__wasmReady === true, null, {timeout: 30000});
  await page.evaluate(() => localStorage.clear());
  await page.reload({waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
}

async function quickFly(page: Page) {
  await page.locator('#start').click();
  await page.locator('#finish-fold').click();
  await page.locator('#next').click();
}

async function settled(page: Page) {
  await expect(page.locator('.flight-status')).toContainText('试飞完成', {timeout: 20000});
}

test.describe('G11 wasm 扩展路径（二）', () => {
  test('EN 模式折序、飞行提示与状态无中文且刷新保持', async ({page}) => {
    await openApp(page);
    await page.locator('#lang-toggle').click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await page.locator('#start').click();
    await expect(page.locator('.fold-panel .section-head')).not.toHaveText(/[一-鿿]/);
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await expect(page.locator('.flight-panel .section-head')).not.toHaveText(/[一-鿿]/);
    await expect(page.locator('.flight-status')).not.toHaveText(/[一-鿿]/);
    await expect(page.locator('#challenge-result')).not.toHaveText(/[一-鿿]/);
    await page.locator('#throw').click();
    await expect(page.locator('.flight-status')).toContainText('Test flight complete', {timeout: 20000});
    await page.locator('#lang-toggle').click();
    await expect(page.locator('.flight-status')).toContainText('试飞完成');
  });

  test('幽灵存档遥测损坏时飞行页仍能正常进入', async ({page}) => {
    await page.addInitScript(() => {
      sessionStorage.setItem('fly-rate', '10');
      localStorage.setItem(dartGhostKey, JSON.stringify({
        version: 4, mode: 'distance',
        flight: {samples: [{t: 0, x: 0, y: 1.5, pitch: 0, z: 'x'}, {t: 4, x: 10, y: 0, pitch: 0, z: 0}], distance: 10, duration: 4, height: 1.5, landed: true},
      }));
    });
    await page.goto(BASE, {waitUntil: 'domcontentloaded'});
    await quickFly(page);
    await expect(page.locator('#throw')).toBeVisible();
  });

  test('双标签机库写入经 storage 事件合并', async ({browser}) => {
    const context = await browser.newContext();
    const a = await context.newPage();
    const b = await context.newPage();
    for (const page of [a, b]) {
      await page.addInitScript(() => sessionStorage.setItem('fly-rate', '10'));
      await page.goto(BASE, {waitUntil: 'domcontentloaded'});
      await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
    }
    await a.evaluate(() => localStorage.clear());
    await b.reload({waitUntil: 'domcontentloaded'});
    const saveFrom = async (page: Page) => {
      await page.locator('#design-start').click();
      await page.locator('#design-guide-center').click();
      await page.locator('#design-hangar').click();
      await page.locator('#hangar-save').click();
    };
    await saveFrom(a);
    await saveFrom(b);
    await expect(a.locator('.hangar-card')).toHaveCount(2, {timeout: 10000});
    const saved = await a.evaluate(() => localStorage.getItem('foldfly-hangar-v2') ?? '');
    expect(JSON.parse(saved).planes).toHaveLength(2);
    await context.close();
  });

  test('损坏的 #design= 链接显示明确状态且工坊仍可用', async ({page}) => {
    await openApp(page, '#design=%');
    await expect(page.getByRole('status')).toHaveText('设计链接无效或来自不兼容版本。');
    await page.locator('[data-plane="dart"]').click();
    await page.locator('#start').click();
    await expect(page.locator('#fold-stage')).toBeVisible();
  });

  test('落地后可再次投掷且不重复结算', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#throw').click();
    await settled(page);
    await page.locator('#throw').click();
    await expect(page.locator('.flight-status')).toContainText('准备起飞');
    await settled(page);
  });

  test('首次试飞解锁成就并在纪录墙显示', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#throw').click();
    await settled(page);
    await page.locator('[data-stage-link="paper"]').click();
    await page.locator('#archive-open').click();
    await expect(page.locator('.records-wall')).toBeVisible();
    await expect(page.locator('.achievement.unlocked')).toContainText('第一次试飞');
    await page.locator('#lang-toggle').click();
    await expect(page.locator('.achievement.unlocked')).toContainText('First Flight');
  });

  test('正式赛滞空项目与锁定侧风横幅', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#mode-comp').click();
    await page.locator('#comp-ev-duration').click();
    const row = page.locator('.comp-row .mono').first();
    for (let i = 0; i < 80; i++) {
      if (/±-/.test((await row.textContent()) ?? '')) break;
      await page.locator('#comp-reroll-seed').click();
    }
    await expect(row).toContainText(/±-/);
    await page.locator('#comp-start').click();
    await page.locator('#throw').click();
    await settled(page);
    await expect(page.locator('.comp-banner')).toContainText('侧风 -');
    await expect(page.locator('.comp-banner')).not.toContainText('侧风 +-');
  });

  test('生涯换纸重折后退出挑战模式', async ({page}) => {
    await openApp(page);
    await page.locator('#career-start').click();
    await page.locator('[data-career-play="dart-basics"]').click();
    await expect(page.locator('.comp-banner')).toContainText('第一架');
    await page.locator('#change').click();
    await expect(page.locator('#start')).toBeVisible();
    await expect(page.locator('.comp-banner')).toBeHidden();
    await page.locator('#start').click();
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await expect(page.locator('#throw')).toBeVisible();
  });

  test('四人比赛完成与排名行数', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#mode-comp').click();
    await page.locator('[data-comp-count="4"]').click();
    await page.locator('#comp-start').click();
    for (let i = 0; i < 12; i++) {
      await page.locator('#throw').click();
      await settled(page);
      await page.locator('#comp-next-turn').first().click();
      if (await page.locator('#standings').isVisible()) break;
    }
    await expect(page.locator('.standings-table tbody tr')).toHaveCount(4);
  });
});
