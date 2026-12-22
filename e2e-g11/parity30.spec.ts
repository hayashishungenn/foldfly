import {test, expect, type Page, type TestInfo} from '@playwright/test';
import {ghostStorageKey} from '../src/game/ghost';

// Go parity suite: maps every legacy TS path in e2e/smoke.spec.ts to the
// Go wasm build (localhost:4175) without TS runtime imports, per taskbook
// A07. Each test name carries its legacy path number so coverage is
// auditable; combined with app/flow/flow2 the Go suite reaches 30+ paths.

const BASE = 'http://localhost:4175/';
const DAILY_ACC_DAY = '2026-12-31';
const DAILY_DUR_DAY = '2027-01-01';
const dailyAccKey = `foldfly-daily-best-${DAILY_ACC_DAY}`;
const dailyDurKey = `foldfly-daily-best-${DAILY_DUR_DAY}`;
const dartGhostDistanceKey = ghostStorageKey('dart', 'distance').replace(/-f\d+-a\d+$/, '-f6-a7');
const dartGhostDurationKey = ghostStorageKey('dart', 'duration').replace(/-f\d+-a\d+$/, '-f6-a7');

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
  await expect(page.locator('#throw')).toBeVisible();
}

async function settled(page: Page) {
  await expect(page.locator('.flight-status')).toContainText('试飞完成', {timeout: 20000});
}

async function clickCanvas(page: Page, cx: number, cy: number) {
  const canvas = page.locator('#fold');
  await canvas.scrollIntoViewIfNeeded();
  const box = (await canvas.boundingBox())!;
  await canvas.click({position: {x: (cx / 960) * box.width, y: (cy / 600) * box.height}});
}

const pageErrorsByPage = new WeakMap<Page, string[]>();

async function bootApp(page: Page, opts: {time?: string; rate?: string; storage?: Record<string, string>} = {}) {
  const errors: string[] = [];
  pageErrorsByPage.set(page, errors);
  page.on('pageerror', (error) => errors.push(String(error)));
  const rate = opts.rate ?? '10';
  await page.addInitScript((r) => sessionStorage.setItem('fly-rate', r), rate);
  await page.goto(BASE, {waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__wasmReady?: boolean}).__wasmReady === true, null, {timeout: 30000});
  await page.evaluate(() => localStorage.clear());
  if (opts.storage) {
    await page.evaluate((entries) => {
      for (const [key, value] of Object.entries(entries)) localStorage.setItem(key, value);
    }, opts.storage);
  }
  await page.reload({waitUntil: 'domcontentloaded'});
  await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
  if (opts.time) await page.clock.setFixedTime(new Date(opts.time));
}

async function storageSnapshot(page: Page): Promise<Record<string, string>> {
  return await page.evaluate(() => Object.fromEntries(Object.entries(localStorage)));
}

async function celebrated(page: Page): Promise<boolean> {
  return await page.evaluate(() => (window as unknown as {__foldflyApp?: {celebrate?: boolean}}).__foldflyApp?.celebrate === true);
}

async function shot(page: Page, testInfo: TestInfo, name: string) {
  await page.screenshot({path: testInfo.outputPath(`${name}.png`)});
}

function expectNoPageErrors(page: Page) {
  expect(pageErrorsByPage.get(page) ?? []).toEqual([]);
}

test.describe('Go parity30: legacy smoke semantic paths on Go wasm', () => {
  test('路径1:选纸选机型快折投掷结算', async ({page}) => {
    await openApp(page);
    await page.locator('[data-weight="70"]').click();
    await page.locator('[data-plane="dart"]').click();
    await quickFly(page);
    await page.locator('#throw').click();
    await settled(page);
    await expect(page.locator('.results div').first()).toContainText(/[0-9]/);
  });

  test('路径2/3:风滑块生效', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#wind').fill('4');
    await page.locator('#wind').dispatchEvent('input');
    await page.locator('#throw').click();
    await settled(page);
    await expect(page.locator('.results div').first()).toContainText(/[0-9]/);
  });

  test('路径4:暂停恢复重投', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#throw').click();
    await page.locator('#pause-flight').click();
    await expect(page.locator('#pause-flight')).toContainText('继续飞行');
    await page.locator('#pause-flight').click();
    await settled(page);
    await page.locator('#throw').click();
    await settled(page);
  });

  test('路径5:分享重开复现', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#crosswind').fill('-2');
    await page.locator('#crosswind').dispatchEvent('input');
    await page.locator('#throw').click();
    await settled(page);
    await page.locator('#share').click();
    const hash = await page.evaluate(() => location.hash);
    expect(hash.startsWith('#flight=')).toBe(true);
    await page.goto(BASE + hash, {waitUntil: 'domcontentloaded'});
    await page.reload({waitUntil: 'domcontentloaded'});
    await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'ready');
    await expect(page.locator('#crosswind')).toHaveValue('-2');
  });

  test('路径1.3:恶意选手名不注入', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#mode-comp').click();
    await page.locator('#comp-ev-duration').click();
    await page.locator('[data-comp-name="0"]').fill('"><img src=x onerror=window.__pwned=1>');
    await page.locator('#comp-start').click();
    expect(await page.evaluate(() => (window as unknown as {__pwned?: boolean}).__pwned ?? false)).toBe(false);
    await expect(page.locator('img[onerror]')).toHaveCount(0);
    await expect(page.locator('.comp-banner')).toContainText('选手 1');
  });

  test('路径9:个人最佳刷新保留', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#throw').click();
    await settled(page);
    await page.reload({waitUntil: 'domcontentloaded'});
    await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
    await quickFly(page);
    const status = await page.locator('.flight-status').textContent();
    expect(status ?? '').not.toContain('—');
  });

  test('配置蓝图刷新与损坏设计链接进工坊', async ({page}) => {
    await page.addInitScript(() => sessionStorage.setItem('fly-rate', '10'));
    await page.goto(BASE + '#design=%', {waitUntil: 'domcontentloaded'});
    await page.waitForFunction(() => (window as unknown as {__wasmReady?: boolean}).__wasmReady === true, null, {timeout: 30000});
    await expect(page.getByRole('status')).toContainText('设计链接无效', {timeout: 15000});
    await page.locator('[data-plane="dart"]').click();
    await page.locator('#start').click();
    await expect(page.locator('#fold-stage')).toBeVisible();
  });

  test('正式赛标准机翼与重赛保留材质', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#mode-comp').click();
    await page.locator('[data-grade="news"]').click();
    await page.locator('#comp-start').click();
    await expect(page.locator('#trim-panel')).toBeHidden();
    for (let i = 0; i < 6; i++) {
      await page.locator('#throw').click();
      await settled(page);
      await page.locator('#comp-next-turn').first().click();
      if (await page.locator('#standings').isVisible()) break;
    }
    await expect(page.locator('#standings')).toBeVisible();
    await page.locator('#comp-rematch').click();
    await expect(page.locator('#comp-setup-info')).toContainText('新闻纸');
  });

  test('折叠预览拖回与手折撤销重做', async ({page}) => {
    await page.setViewportSize({width: 390, height: 850});
    await openApp(page);
    await page.emulateMedia({reducedMotion: 'reduce'});
    await page.locator('#start').click();
    const scrubbed = await page.evaluate(() => {
      const slider = document.querySelector<HTMLInputElement>('#fold-preview')!;
      slider.value = '60';
      slider.dispatchEvent(new Event('input', {bubbles: true}));
      const middle = (document.querySelector('#fold-preview-value') as HTMLElement).textContent;
      slider.value = '0';
      slider.dispatchEvent(new Event('input', {bubbles: true}));
      const back = (document.querySelector('#fold-preview-value') as HTMLElement).textContent;
      return {changed: middle === '60%', reverted: back === '0%'};
    });
    expect(scrubbed).toEqual({changed: true, reverted: true});
    await page.locator('#fold-next').click();
    await expect(page.locator('#fold-count')).toBeVisible();
    await page.locator('#back').click();
    await page.locator('#redo').click();
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await expect(page.locator('#throw')).toBeVisible();
  });

  test('路径10:320px流程与44px目标', async ({page}) => {
    await page.setViewportSize({width: 320, height: 700});
    await openApp(page);
    await quickFly(page);
    await page.locator('#throw').click();
    await settled(page);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
    for (const selector of ['#throw', '#pause-flight', '#lang-toggle']) {
      const box = await page.locator(selector).boundingBox();
      expect(box, selector).not.toBeNull();
      expect(box!.height, selector).toBeGreaterThanOrEqual(44);
    }
  });

  test('路径13/14:设计吸附折痕与纸外拒绝', async ({page}) => {
    await openApp(page);
    await page.locator('#design-start').click();
    await clickCanvas(page, 484, 282);
    await clickCanvas(page, 480, 500);
    await expect(page.locator('.section-head p').nth(1)).toContainText('1 道折痕');
    await page.locator('#design-guide-h').click();
    await expect(page.locator('.section-head p').nth(1)).toContainText('2 道折痕');
    await clickCanvas(page, 20, 20);
    await clickCanvas(page, 480, 400);
    await expect(page.locator('#design-error')).toContainText('折痕端点必须在纸面范围内');
  });

  test('路径11:负侧风横幅符号', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#mode-comp').click();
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

  test('路径16:i18n切换英文与刷新保持', async ({page}) => {
    await openApp(page);
    await expect(page.locator('#title')).toContainText('从一张纸开始');
    await page.locator('#lang-toggle').click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await expect(page.locator('#title')).toContainText('Start with a single sheet');
    await page.reload({waitUntil: 'domcontentloaded'});
    await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await page.locator('#lang-toggle').click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'zh');
  });

  test('路径17:设计链接重开恢复', async ({page}) => {
    await openApp(page);
    await page.locator('#design-start').click();
    await page.locator('#design-guide-center').click();
    await page.locator('#design-share').click();
    const hash = await page.evaluate(() => location.hash);
    expect(hash.startsWith('#design=')).toBe(true);
    await page.goto(BASE + hash, {waitUntil: 'domcontentloaded'});
    await page.reload({waitUntil: 'domcontentloaded'});
    await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'design');
    await expect(page.locator('.section-head p').nth(1)).toContainText('1 道折痕');
  });

  test('路径19:不兼容设计链接不死界面', async ({page}) => {
    await openApp(page, '#design=%');
    await expect(page.getByRole('status')).toContainText('设计链接无效');
    await page.locator('[data-plane="dart"]').click();
    await page.locator('#start').click();
    await expect(page.locator('#fold-stage')).toBeVisible();
  });

  test('路径20:动画中切语言不软锁', async ({page}) => {
    await openApp(page);
    await page.locator('#start').click();
    await page.locator('#auto').click();
    await page.locator('#lang-toggle').click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await page.locator('#auto').click();
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await expect(page.locator('#throw')).toBeVisible();
  });

  test('路径26:飞行页切语言即时回译', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#lang-toggle').click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await expect(page.locator('#throw')).toContainText('Throw');
    await page.locator('#throw').click();
    await expect(page.locator('.flight-status')).toContainText('Test flight complete', {timeout: 20000});
    await page.locator('#lang-toggle').click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'zh');
  });

  test('路径27:EN图鉴生涯纪录墙无中文', async ({page}) => {
    await openApp(page);
    await page.locator('#lang-toggle').click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await page.locator('#archive-open').click();
    await expect(page.locator('.records-wall')).not.toHaveText(/[一-鿿]/);
    await page.locator('[data-stage-link="paper"]').click();
    await page.locator('#career-start').click();
    await expect(page.locator('.career-grid')).not.toHaveText(/[一-鿿]/);
  });

  test('路径28:EN折序飞行无中文', async ({page}) => {
    await openApp(page);
    await page.locator('#lang-toggle').click();
    await page.locator('#start').click();
    await expect(page.locator('.fold-panel .section-head')).not.toHaveText(/[一-鿿]/);
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await expect(page.locator('.flight-panel .section-head')).not.toHaveText(/[一-鿿]/);
    await expect(page.locator('.flight-status')).not.toHaveText(/[一-鿿]/);
  });

  test('机库重命名与复制', async ({page}) => {
    await openApp(page);
    await page.locator('#design-start').click();
    await page.locator('#design-guide-center').click();
    await page.locator('#design-hangar').click();
    await page.locator('#hangar-save').click();
    await expect(page.locator('.hangar-card')).toHaveCount(1);
    await page.locator('#hangar-name').fill('重命名机');
    await page.locator('#hangar-rename').click();
    await expect(page.locator('.hangar-card')).toHaveCount(1);
    await page.locator('#hangar-copy').click();
    await expect(page.locator('.hangar-card')).toHaveCount(2);
    await expect(page.locator('.hangar-detail').first()).toContainText('重命名机');
  });

  test('设计台撤销重做与对角引导', async ({page}) => {
    await openApp(page);
    await page.locator('#design-start').click();
    await page.locator('#design-guide-center').click();
    await expect(page.locator('.section-head p').nth(1)).toContainText('1 道折痕');
    await page.locator('#design-undo').click();
    await expect(page.locator('.section-head p').nth(1)).toContainText('0 道折痕');
    await page.locator('#design-redo').click();
    await expect(page.locator('.section-head p').nth(1)).toContainText('1 道折痕');
    await page.locator('#design-guide-diag').click();
    await expect(page.locator('.section-head p').nth(1)).toContainText('2 道折痕');
  });

  test('三维开关失败回退二维', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#view3d-toggle').click();
    // Headless Chrome may or may not offer WebGL; either way the 2D canvas
    // must stay authoritative and a throw must still settle.
    await page.waitForTimeout(1200);
    await page.locator('#throw').click();
    await settled(page);
    await expect(page.locator('#fold')).toBeVisible();
    const status = await page.locator('#view3d-status').textContent();
    expect(status ?? '').toMatch(/三维不可用|3D unavailable|^$/);
  });

  test('三维开关状态同步与二次打开不崩溃', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    const toggle = page.locator('#view3d-toggle');
    await toggle.click();
    await page.waitForTimeout(800);
    const pressed = await toggle.getAttribute('aria-pressed');
    if (pressed !== 'true') {
      // Bridge failed to come up; the toggle must stay off.
      expect(pressed).toBe('false');
    } else {
      // Bridge is up: turning it off disposes and hides the 3D canvas.
      await toggle.click();
      await expect(toggle).toHaveAttribute('aria-pressed', 'false');
      await expect(page.locator('#flight3d')).toBeHidden();
      // Turning it back on rebuilds from scratch without error.
      await toggle.click();
      await page.waitForTimeout(800);
      await page.locator('#throw').click();
      await settled(page);
      await expect(page.locator('#fold')).toBeVisible();
    }
  });

  test('三维上下文丢失回退二维且开关同步', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    const toggle = page.locator('#view3d-toggle');
    await toggle.click();
    await page.waitForTimeout(800);
    const pressed = await toggle.getAttribute('aria-pressed');
    if (pressed !== 'true') {
      // No WebGL in this environment: nothing to lose.
      expect(pressed).toBe('false');
      return;
    }
    // Simulate the GPU context loss through the bridge test hook; Go must
    // hide the 3D canvas, show the reason, and keep 2D authoritative.
    await page.evaluate(() => {
      const mod = (window as unknown as {__foldflyBridgeModule?: {createFlight3DBridge?: unknown}}).__foldflyBridgeModule;
      void mod;
    });
    await page.evaluate(() => {
      const canvas = document.getElementById('flight3d') as HTMLCanvasElement | null;
      canvas?.dispatchEvent(new Event('webglcontextlost'));
    });
    await expect(toggle).toHaveAttribute('aria-pressed', 'false', {timeout: 10000});
    await expect(page.locator('#flight3d')).toBeHidden();
    const status = await page.locator('#view3d-status').textContent();
    expect(status ?? '').toMatch(/上下文丢失|context lost/);
    await page.locator('#throw').click();
    await settled(page);
    await expect(page.locator('#fold')).toBeVisible();
  });

  test('深层分析面板展开显示极曲线与阶段', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#throw').click();
    await settled(page);
    await page.locator('#aero-deep-panel summary').click();
    await expect(page.locator('#aero-deep-content .phase-card').first()).toBeVisible({timeout: 10000});
    const html = await page.locator('#aero-deep-content').innerHTML();
    expect(html).toContain('最大滑翔比');
    expect(html).toContain('临界失速点');
    // Sweep best-angle row must carry a real optimum, not the zero stub.
    expect(html).not.toContain('距离 0° (0.0m)');
  });

  test('指针取消与切页不重复结算', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#throw').click();
    await page.locator('#pause-flight').click();
    await expect(page.locator('#pause-flight')).toContainText('继续飞行');
    await page.evaluate(() => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await page.locator('#pause-flight').click();
    await settled(page);
    await page.locator('#throw').click();
    await settled(page);
  });

  test('D03 四镜头切换不改成绩', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    for (const act of ['cam-side', 'cam-follow', 'cam-top', 'cam-pano']) {
      await page.locator(`[data-act="${act}"]`).click();
    }
    await page.locator('#throw').click();
    await settled(page);
    await expect(page.locator('.results div').first()).toContainText(/[0-9]/);
  });

  test('E04 每日挑战冻结条件与本地最佳', async ({page}) => {
    await openApp(page);
    await quickFly(page);
    await page.locator('#daily-start').click();
    await expect(page.locator('#daily-info')).toContainText(/风|距离赛|滞空赛|精准赛/, {timeout: 10000});
    await page.locator('#throw').click();
    await settled(page);
    const info = await page.locator('#daily-info').textContent();
    expect(info ?? '').toMatch(/今日最佳|Today best/);
    const key = await page.evaluate(() => Object.keys(localStorage).find(k => k.startsWith('foldfly-daily-best-')));
    expect(key).toBeTruthy();
  });

  test('键盘手折可提交一步', async ({page}) => {
    await openApp(page);
    await page.locator('#start').click();
    await page.locator('#fold-step').focus();
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('Enter');
    await page.waitForTimeout(1500);
    const state = await page.evaluate(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage);
    expect(state).toBe('fold');
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await expect(page.locator('#throw')).toBeVisible();
  });

  test('D1 每日挑战冻结条件、跨日续场与重开', async ({page}, testInfo) => {
    await bootApp(page, {time: '2026-12-31T23:59:59Z', rate: '1'});
    await quickFly(page);
    await page.locator('#daily-start').click();
    const info = page.locator('#daily-info');
    await expect(info).toHaveText('2026-12-31 · 精准赛 · 风 +2.0/-0.5m/s · 靶线 11m');
    await expect(page.locator('#wind')).toBeDisabled();
    await expect(page.locator('#crosswind')).toBeDisabled();
    await expect(page.locator('#wind')).toHaveValue('2');
    await expect(page.locator('#crosswind')).toHaveValue('-0.5');
    await expect(page.locator('#wind')).toHaveAttribute('step', '0.5');
    await expect(page.locator('#crosswind')).toHaveAttribute('step', '0.5');
    await page.evaluate(() => {
      for (const [id, value] of [['wind', '4'], ['crosswind', '3']]) {
        const el = document.querySelector<HTMLInputElement>('#' + id)!;
        el.value = value;
        el.dispatchEvent(new Event('input', {bubbles: true}));
      }
    });
    await expect(page.locator('#wind')).toHaveValue('2');
    await expect(page.locator('#crosswind')).toHaveValue('-0.5');
    await expect(info).toHaveText('2026-12-31 · 精准赛 · 风 +2.0/-0.5m/s · 靶线 11m');
    await shot(page, testInfo, 'D1-start');
    await page.locator('#throw').click();
    expect(await page.evaluate(() => (window as unknown as {__foldflyApp?: {done?: boolean}}).__foldflyApp?.done === true)).toBe(false);
    await page.clock.setFixedTime(new Date('2027-01-01T00:00:01Z'));
    await settled(page);
    await expect(info).toContainText('2026-12-31 · 精准赛 · 风 +2.0/-0.5m/s · 靶线 11m');
    await expect(info).toContainText(/今日最佳 \d+\.\d{2} m/);
    await expect(info).not.toContainText(DAILY_DUR_DAY);
    await expect(info).not.toContainText('滞空赛');
    const firstResult = await page.locator('.results div').allTextContents();
    const firstAcc = await page.evaluate((key) => localStorage.getItem(key), dailyAccKey);
    expect(firstAcc).toMatch(/^\d+\.\d{4}$/);
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyDurKey)).toBeNull();
    expect(await page.evaluate(() => Object.keys(localStorage).filter((key) => key.startsWith('foldfly-ghost-') || key.startsWith('foldfly.competition.pb.') || key === 'foldfly-career-v1'))).toEqual([]);
    expect(await celebrated(page)).toBe(false);
    await shot(page, testInfo, 'D1-midnight');
    await page.locator('#throw').click();
    await expect(page.locator('.flight-status')).toContainText('准备起飞');
    await settled(page);
    expect(await page.locator('.results div').allTextContents()).toEqual(firstResult);
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toBe(firstAcc);
    await expect(info).toContainText('2026-12-31 · 精准赛');
    await expect(info).toContainText(/今日最佳 \d+\.\d{2} m/);
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyDurKey)).toBeNull();
    await page.locator('#daily-start').click();
    await expect(info).toHaveText('2027-01-01 · 滞空赛 · 风 +0.0/-0.5m/s');
    await expect(info).not.toContainText('靶线');
    await expect(page.locator('#wind')).toBeDisabled();
    await expect(page.locator('#crosswind')).toBeDisabled();
    await expect(page.locator('#wind')).toHaveValue('0');
    await expect(page.locator('#crosswind')).toHaveValue('-0.5');
    await page.locator('#throw').click();
    await settled(page);
    await expect(info).toContainText('2027-01-01 · 滞空赛 · 风 +0.0/-0.5m/s');
    await expect(info).toContainText(/今日最佳 \d+\.\d{2} s/);
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyDurKey)).toMatch(/^\d+\.\d{4}$/);
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toBe(firstAcc);
    await shot(page, testInfo, 'D1-restart');
    expectNoPageErrors(page);
  });

  test('D2 每日精准最佳方向、保旧与更优更新', async ({page}, testInfo) => {
    await bootApp(page, {time: '2026-12-31T12:00:00Z', storage: {[dailyAccKey]: '0.0000'}});
    await quickFly(page);
    await page.locator('#daily-start').click();
    await page.locator('#throw').click();
    await settled(page);
    const info = page.locator('#daily-info');
    await expect(info).toContainText('2026-12-31 · 精准赛');
    await expect(info).toContainText('今日最佳 0.00 m');
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toBe('0.0000');
    expect((await page.locator('.results div').allTextContents())[0]).not.toBe('0.0 m');
    await page.locator('#change').click();
    await page.evaluate((key) => localStorage.setItem(key, '999.0000'), dailyAccKey);
    await quickFly(page);
    await page.locator('#daily-start').click();
    await page.locator('#throw').click();
    await settled(page);
    const stored = await page.evaluate((key) => localStorage.getItem(key), dailyAccKey);
    expect(stored).toMatch(/^\d+\.\d{4}$/);
    expect(stored).not.toBe('999.0000');
    expect(Number(stored)).toBeLessThan(999);
    await expect(info).toContainText(`今日最佳 ${Number(stored).toFixed(2)} m`);
    await shot(page, testInfo, 'D2-best');
    expectNoPageErrors(page);
  });

  test('D2 每日最佳写入失败不把未保存值报作已保存', async ({page}, testInfo) => {
    await bootApp(page, {time: '2026-12-31T12:00:00Z'});
    await quickFly(page);
    await page.evaluate((key) => {
      localStorage.setItem(key, '999.0000');
      const original = Storage.prototype.setItem;
      Storage.prototype.setItem = function (this: Storage, name: string, value: string) {
        if (String(name).startsWith('foldfly-daily-best-')) {
          throw new DOMException('quota denied', 'QuotaExceededError');
        }
        return original.call(this, name, value);
      };
    }, dailyAccKey);
    await page.locator('#daily-start').click();
    await page.locator('#throw').click();
    await settled(page);
    await expect(page.locator('#app-notice')).toContainText('每日挑战最佳保存失败');
    await expect(page.locator('#daily-info')).toContainText('今日最佳 999.00 m');
    await expect(page.locator('#daily-info')).not.toContainText('0.00 m');
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toBe('999.0000');
    await shot(page, testInfo, 'D2-write-fail');
    expectNoPageErrors(page);
  });

  test('D3 每日空存档隔离：不写幽灵/PB/生涯/庆祝，退出后各模式不写每日键', async ({page}, testInfo) => {
    await bootApp(page, {time: '2026-12-31T12:00:00Z'});
    await quickFly(page);
    const before = await storageSnapshot(page);
    await page.locator('#daily-start').click();
    await page.locator('#throw').click();
    await settled(page);
    const afterDaily = await storageSnapshot(page);
    expect(Object.keys(afterDaily).filter((key) => !(key in before))).toEqual([dailyAccKey]);
    expect(afterDaily[dailyAccKey]).toMatch(/^\d+\.\d{4}$/);
    expect(Object.keys(afterDaily).filter((key) => key.startsWith('foldfly-ghost-') || key.startsWith('foldfly.competition.pb.') || key === 'foldfly-career-v1')).toEqual([]);
    expect(await celebrated(page)).toBe(false);
    const dailyValue = afterDaily[dailyAccKey];
    await shot(page, testInfo, 'D3-daily');
    await page.locator('#change').click();
    await expect(page.locator('#daily-info')).toHaveText('');
    await quickFly(page);
    await page.locator('#throw').click();
    await settled(page);
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toBe(dailyValue);
    expect(await page.evaluate(() => Object.keys(localStorage).filter((key) => key.startsWith('foldfly-ghost-')).length)).toBeGreaterThan(0);
    expect(await celebrated(page)).toBe(true);
    await page.locator('#mode-comp').click();
    await page.locator('#comp-start').click();
    await page.locator('#throw').click();
    await settled(page);
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toBe(dailyValue);
    expect(await page.evaluate(() => Object.keys(localStorage).some((key) => key.startsWith('foldfly.competition.pb.')))).toBe(true);
    expect(await celebrated(page)).toBe(false);
    await page.locator('#comp-abort').click();
    await page.locator('[data-stage-link="paper"]').click();
    await page.locator('#career-start').click();
    await page.locator('[data-career-play="dart-basics"]').click();
    await expect(page.locator('.comp-banner')).toContainText('第一架');
    await page.locator('#throw').click();
    await expect(page.locator('#challenge-result')).toContainText('关卡完成', {timeout: 20000});
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toBe(dailyValue);
    expect(await page.evaluate(() => Object.keys(localStorage).some((key) => key.startsWith('foldfly-career')))).toBe(true);
    await page.locator('#change').click();
    const ghostBeforeDesign = await page.evaluate(() => JSON.stringify(Object.entries(localStorage).filter(([key]) => key.startsWith('foldfly-ghost-')).sort()));
    await page.locator('#design-start').click();
    await page.locator('#design-guide-center').click();
    // Same valid flyable design as flow.spec: open wings plus a second 40% crease.
    await page.locator('#design-open').click();
    await page.locator('#design-snap').click();
    await clickCanvas(page, 449, 71);
    await clickCanvas(page, 449, 492);
    await expect(page.locator('.section-head p').nth(1)).toContainText('2 道折痕');
    await page.locator('#design-fly').click();
    await expect(page.locator('.flight-status')).toContainText('试飞完成', {timeout: 20000});
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toBe(dailyValue);
    expect(await page.evaluate(() => JSON.stringify(Object.entries(localStorage).filter(([key]) => key.startsWith('foldfly-ghost-')).sort()))).toBe(ghostBeforeDesign);
    expectNoPageErrors(page);
  });

  test('D3 已有经典幽灵时每日不覆盖不庆祝，退出后自由飞行可刷新', async ({page}, testInfo) => {
    const low = (mode: string) => JSON.stringify({
      version: 4, mode,
      flight: {samples: [{t: 0, x: 0, y: 1.5, pitch: 0, z: 0}, {t: 0.5, x: 0.5, y: 0, pitch: 0, z: 0}], distance: 0.5, duration: 0.5, height: 1.5, landed: true},
    });
    const prefill = {[dartGhostDistanceKey]: low('distance'), [dartGhostDurationKey]: low('duration')};
    await bootApp(page, {time: '2026-12-31T12:00:00Z', storage: prefill});
    await quickFly(page);
    await page.locator('#daily-start').click();
    await page.locator('#throw').click();
    await settled(page);
    expect(await page.evaluate((key) => localStorage.getItem(key), dartGhostDistanceKey)).toBe(prefill[dartGhostDistanceKey]);
    expect(await page.evaluate((key) => localStorage.getItem(key), dartGhostDurationKey)).toBe(prefill[dartGhostDurationKey]);
    expect(await celebrated(page)).toBe(false);
    const dailyValue = await page.evaluate((key) => localStorage.getItem(key), dailyAccKey);
    expect(dailyValue).toMatch(/^\d+\.\d{4}$/);
    await shot(page, testInfo, 'D3-ghost-preserved');
    await page.locator('#change').click();
    await quickFly(page);
    await page.locator('#throw').click();
    await settled(page);
    const updated = await page.evaluate((key) => localStorage.getItem(key), dartGhostDistanceKey);
    expect(updated).not.toBeNull();
    expect(updated).not.toBe(prefill[dartGhostDistanceKey]);
    expect(JSON.parse(updated!).flight.distance).toBeGreaterThan(0.5);
    expect(await celebrated(page)).toBe(true);
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toBe(dailyValue);
    expectNoPageErrors(page);
  });

  test('D3 飞行中退出每日不串场，旧成绩不延后结算', async ({page}) => {
    await bootApp(page, {time: '2026-12-31T12:00:00Z', rate: '1'});
    await quickFly(page);
    await page.locator('#daily-start').click();
    await page.locator('#throw').click();
    expect(await page.evaluate(() => (window as unknown as {__foldflyApp?: {done?: boolean}}).__foldflyApp?.done === true)).toBe(false);
    await page.locator('#change').click();
    await expect(page.locator('#start')).toBeVisible();
    await expect(page.locator('#daily-info')).toHaveText('');
    await page.waitForTimeout(1500);
    expect(await page.evaluate(() => localStorage.getItem('foldfly-daily-best-2026-12-31'))).toBeNull();
    await page.locator('#start').click();
    await page.locator('#finish-fold').click();
    await page.locator('#next').click();
    await page.locator('#throw').click();
    await settled(page);
    expect(await page.evaluate(() => localStorage.getItem('foldfly-daily-best-2026-12-31'))).toBeNull();
    expect(await page.evaluate(() => Object.keys(localStorage).some((key) => key.startsWith('foldfly-ghost-')))).toBe(true);
    expectNoPageErrors(page);
  });

  test('D3 从正式赛或生涯进入每日会排除旧模式残留', async ({page}) => {
    await bootApp(page, {time: '2026-12-31T12:00:00Z'});
    await quickFly(page);
    await page.locator('#mode-comp').click();
    await page.locator('#comp-start').click();
    await page.locator('#throw').click();
    await settled(page);
    const afterComp = await storageSnapshot(page);
    const pbKeys = Object.keys(afterComp).filter((key) => key.startsWith('foldfly.competition.pb.'));
    expect(pbKeys.length).toBeGreaterThan(0);
    await page.locator('#daily-start').click();
    await expect(page.locator('.comp-banner')).toBeHidden();
    await expect(page.locator('#daily-info')).toContainText('2026-12-31 · 精准赛');
    await page.locator('#throw').click();
    await settled(page);
    const afterDaily = await storageSnapshot(page);
    for (const key of pbKeys) expect(afterDaily[key]).toBe(afterComp[key]);
    expect(await page.evaluate((key) => localStorage.getItem(key), dailyAccKey)).toMatch(/^\d+\.\d{4}$/);
    expect(await celebrated(page)).toBe(false);
    await page.locator('#change').click();
    await page.locator('#career-start').click();
    await page.locator('[data-career-play="dart-basics"]').click();
    await expect(page.locator('.comp-banner')).toContainText('第一架');
    const careerBefore = await page.evaluate(() => localStorage.getItem('foldfly-career-v1'));
    await page.locator('#daily-start').click();
    await expect(page.locator('.comp-banner')).toBeHidden();
    await expect(page.locator('#challenge-result')).toHaveText('');
    await page.locator('#throw').click();
    await settled(page);
    expect(await page.evaluate(() => localStorage.getItem('foldfly-career-v1'))).toBe(careerBefore);
    expect(await celebrated(page)).toBe(false);
    expectNoPageErrors(page);
  });

  test('D1返修 调整角度力度后退出并刷新保留自由飞行风况', async ({page}, testInfo) => {
    await bootApp(page, {time: '2026-12-31T12:00:00Z'});
    await quickFly(page);
    const setSlider = async (id: string, value: string) => {
      await page.locator('#' + id).fill(value);
      await page.locator('#' + id).dispatchEvent('input');
    };
    const readConfig = async () => await page.evaluate(() => JSON.parse(localStorage.getItem('foldfly-g11-config') ?? '{}'));
    await setSlider('wind', '-3');
    await setSlider('crosswind', '1');
    expect(await readConfig()).toMatchObject({wind: -3, crosswind: 1});
    await page.locator('#daily-start').click();
    await expect(page.locator('#daily-info')).toContainText('2026-12-31 · 精准赛 · 风 +2.0/-0.5m/s');
    await expect(page.locator('#wind')).toHaveValue('2');
    await expect(page.locator('#crosswind')).toHaveValue('-0.5');
    await setSlider('angle', '40');
    await setSlider('speed', '20');
    expect(await readConfig()).toMatchObject({angle: 40, speed: 20});
    await expect(page.locator('#wind')).toHaveValue('2');
    await expect(page.locator('#crosswind')).toHaveValue('-0.5');
    await page.locator('#change').click();
    await expect(page.locator('#daily-info')).toHaveText('');
    await page.reload({waitUntil: 'domcontentloaded'});
    await page.waitForFunction(() => (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper');
    await quickFly(page);
    await expect(page.locator('#angle')).toHaveValue('40');
    await expect(page.locator('#speed')).toHaveValue('20');
    await expect(page.locator('#wind')).toHaveValue('-3');
    await expect(page.locator('#crosswind')).toHaveValue('1');
    await expect(page.locator('#wind')).toBeEnabled();
    await expect(page.locator('#crosswind')).toBeEnabled();
    await expect(page.locator('#wind')).toHaveAttribute('step', '1');
    await expect(page.locator('#crosswind')).toHaveAttribute('step', '1');
    await expect(page.locator('#daily-info')).toHaveText('');
    expect(await readConfig()).toMatchObject({angle: 40, speed: 20, wind: -3, crosswind: 1});
    await page.locator('#throw').click();
    await settled(page);
    await shot(page, testInfo, 'D1-rework-refresh');
    expectNoPageErrors(page);
  });

  test('D2返修 负数历史精准成绩按无效记录由有效成绩替换', async ({page}, testInfo) => {
    await bootApp(page, {time: '2026-12-31T12:00:00Z', storage: {[dailyAccKey]: '-0.5000'}});
    await quickFly(page);
    await page.locator('#daily-start').click();
    await page.locator('#throw').click();
    await settled(page);
    const info = page.locator('#daily-info');
    const stored = await page.evaluate((key) => localStorage.getItem(key), dailyAccKey);
    expect(stored).toMatch(/^\d+\.\d{4}$/);
    expect(Number(stored)).toBeGreaterThanOrEqual(0);
    expect(stored).not.toBe('-0.5000');
    await expect(info).toContainText(`今日最佳 ${Number(stored).toFixed(2)} m`);
    await expect(info).not.toContainText('-0.50');
    await shot(page, testInfo, 'D2-rework-negative-stored');
    expectNoPageErrors(page);
  });
});
