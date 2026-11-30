import {test, expect} from '@playwright/test';
import fs from 'node:fs';

test('Go wasm 在浏览器中画帧、localStorage 往返并报告 Three.js 探针', async ({page}) => {
  await page.goto('/');
  await page.waitForFunction(() => (window as any).__foldflySpike?.ready === true && (window as any).__foldflyThreeProbe !== undefined);
  const spike = await page.evaluate(() => (window as any).__foldflySpike);
  expect(spike.module).toBe('wasm');
  expect(spike.frames).toBeGreaterThanOrEqual(2);
  expect(spike.storage).toBe('roundtrip-ok');
  expect(spike.storageError).toBe('');
  const pixel = await page.evaluate(() => {
    const canvas = document.getElementById('frame') as HTMLCanvasElement;
    return Array.from(canvas.getContext('2d')!.getImageData(30, 30, 1, 1).data);
  });
  expect(pixel.slice(0, 3)).toEqual([31, 58, 95]); // --ink #1F3A5F
  const probe = await page.evaluate(() => (window as any).__foldflyThreeProbe);
  expect(probe).toBeDefined();
});

test('WebGL 不可用回退 2D：画布仍由 Go 绘制', async ({page}) => {
  await page.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (kind: string, ...rest: any[]) {
      if (String(kind).startsWith('webgl') || kind === 'experimental-webgl') return null;
      return (original as any).call(this, kind, ...rest);
    } as any;
  });
  await page.goto('/');
  await page.waitForFunction(() => (window as any).__foldflySpike?.ready === true && (window as any).__foldflyThreeProbe !== undefined);
  const probe = await page.evaluate(() => (window as any).__foldflyThreeProbe);
  expect(probe.available).toBe(false);
  expect(probe.reason).not.toBe('');
  const spike = await page.evaluate(() => (window as any).__foldflySpike);
  expect(spike.webgl).toBe(false);
  expect(spike.frames).toBeGreaterThanOrEqual(2);
});

test('采集 G2 浏览器帧率、冷启动与包体数据', async ({page}) => {
  await page.goto('/');
  await page.waitForFunction(() => (window as any).__foldflySpike?.frames >= 20 && (window as any).__foldflyThreeProbe !== undefined);
  const a = await page.evaluate(() => ({...(window as any).__foldflySpike}));
  await page.waitForTimeout(1000);
  const b = await page.evaluate(() => ({...(window as any).__foldflySpike}));
  const elapsedMs = b.lastFrameAt - a.lastFrameAt;
  const fps = ((b.frames - a.frames) / elapsedMs) * 1000;
  expect(fps).toBeGreaterThan(0);
  const data = {
    firstFrameAtMs: a.firstFrameAt,
    sampledFrames: b.frames - a.frames,
    elapsedMs,
    fps,
    frameBudgetMs: elapsedMs / (b.frames - a.frames),
    wasmBytes: fs.statSync('cmd/foldfly/web/main.wasm').size,
    threeBytes: fs.statSync('cmd/foldfly/web/vendor/three.module.js').size,
    threeProbe: await page.evaluate(() => (window as any).__foldflyThreeProbe),
    node: process.version,
  };
  fs.mkdirSync('tests/golden/g2-numeric', {recursive: true});
  fs.writeFileSync('tests/golden/g2-numeric/browser.json', JSON.stringify(data, null, 2) + '\n');
});
