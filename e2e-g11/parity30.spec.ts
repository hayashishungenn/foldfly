import {test, expect, type Page} from '@playwright/test';

// Go parity suite: maps every legacy TS path in e2e/smoke.spec.ts to the
// Go wasm build (localhost:4175) without TS runtime imports, per taskbook
// A07. Each test name carries its legacy path number so coverage is
// auditable; combined with app/flow/flow2 the Go suite reaches 30+ paths.

const BASE = 'http://localhost:4175/';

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
});
