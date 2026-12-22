import {test, expect, type Page} from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import {execFileSync} from 'node:child_process';

// Unified solver verification against the real Go WASM application entry.
// The fixed-sample spec is shared with cmd/tools/sim-samples and the frozen TS
// baseline script; the browser probe runs the same internal/flight pipeline.

const BASE = 'http://localhost:4175/';
const SAMPLES = path.join(process.cwd(), 'tests', 'fixed-samples', 'samples.json');
const BASELINE = path.join(process.cwd(), 'tests', 'fixed-samples', 'baseline-go.json');

type FixedSampleOut = {
  id: string;
  ok: boolean;
  digest?: string;
  distance: number;
  duration: number;
  height: number;
  drift: number;
  landed: boolean;
  sampleCount: number;
  samplesDigest?: string;
  samples?: Array<Record<string, number>>;
};
type FixedOutput = {schema: number; model: string; samples: FixedSampleOut[]};

const sampleFields = ['t', 'x', 'y', 'pitch', 'z', 'psi', 'phi', 'vx', 'vy', 'vz', 'alpha', 'beta', 'airSpeed', 'q', 'cl', 'cd', 'ax', 'ay', 'az'];

test('统一气动：浏览器 WASM 固定样本与 Go 原生结果在 1e-8 容差内一致', async ({page}) => {
  const spec = fs.readFileSync(SAMPLES, 'utf8');
  const baseline = JSON.parse(fs.readFileSync(BASELINE, 'utf8')) as FixedOutput;
  // Run the native tool once so browser samples can be compared field-by-field
  // (the committed baseline is a compact summary without trajectories).
  const native = JSON.parse(execFileSync('go', ['run', './cmd/tools/sim-samples'], {
    cwd: process.cwd(), encoding: 'utf8', maxBuffer: 64 * 1024 * 1024,
  })) as FixedOutput;
  const errors: string[] = [];
  page.on('pageerror', error => errors.push(String(error)));

  await page.goto(BASE, {waitUntil: 'domcontentloaded'});
  await page.waitForFunction(
    () => (window as unknown as {__wasmReady?: boolean; __foldflyRunFixedSamples?: unknown}).__wasmReady === true
      && typeof (window as unknown as {__foldflyRunFixedSamples?: unknown}).__foldflyRunFixedSamples === 'function',
    null,
    {timeout: 30000},
  );
  const outputText = await page.evaluate(
    (input) => (window as unknown as {__foldflyRunFixedSamples: (s: string) => string}).__foldflyRunFixedSamples(input),
    spec,
  );
  const output = JSON.parse(outputText) as FixedOutput;
  expect(output.schema).toBe(1);
  expect(output.model).toBe('legacy-empirical-v7');
  expect(output.samples.length).toBe(baseline.samples.length);

  const baseById = new Map(baseline.samples.map(s => [s.id, s]));
  const nativeById = new Map(native.samples.map(s => [s.id, s]));
  const tol = 1e-8;
  let maxScalar = 0;
  let maxSample = 0;
  for (const got of output.samples) {
    const want = baseById.get(got.id);
    const alt = nativeById.get(got.id);
    expect(want, `baseline entry for ${got.id}`).toBeTruthy();
    expect(alt, `native entry for ${got.id}`).toBeTruthy();
    expect(got.ok, `${got.id} ok`).toBe(true);
    expect(got.digest).toBe(want!.digest);
    expect(got.landed).toBe(want!.landed);
    expect(got.sampleCount).toBe(want!.sampleCount);
    for (const field of ['distance', 'duration', 'height', 'drift'] as const) {
      const diff = Math.abs(got[field] - want![field]);
      maxScalar = Math.max(maxScalar, diff);
    }
    expect(got.samples?.length).toBe(alt!.samples?.length);
    // Collect the field-wise maximum first and assert once: per-field
    // expect() calls over 66 cases x ~200 samples x 19 fields stall the
    // worker (W7 audit finding) while adding no signal beyond the max.
    for (let i = 0; i < (got.samples?.length ?? 0); i++) {
      for (const field of sampleFields) {
        const diff = Math.abs((got.samples![i][field] ?? 0) - (alt!.samples![i][field] ?? 0));
        maxSample = Math.max(maxSample, diff);
      }
    }
  }
  expect(maxScalar, 'max scalar diff vs baseline').toBeLessThanOrEqual(tol);
  expect(maxSample, 'max sample diff vs native').toBeLessThanOrEqual(tol);
  console.log(`[solver-unify] fixed samples wasm-vs-native: maxScalar=${maxScalar.toExponential(3)} maxSample=${maxSample.toExponential(3)}`);
  expect(errors).toEqual([]);
});

test('统一气动：WASM 加载失败显示明确提示并支持重试', async ({page}) => {
  let fail = true;
  await page.route('**/main.wasm', async route => {
    if (fail) {
      await route.fulfill({status: 404, contentType: 'text/plain', body: 'missing wasm'});
    } else {
      await route.continue();
    }
  });
  await page.goto(BASE, {waitUntil: 'domcontentloaded'});
  await expect(page.locator('#boot-error')).toBeVisible({timeout: 15000});
  await expect(page.locator('#boot-error')).toContainText('载入失败');
  await expect(page.locator('#boot-error')).toContainText('Failed to load');
  await expect(page.locator('.boot-detail')).toContainText('HTTP 404');
  const state = await page.evaluate(() => ({
    ready: (window as unknown as {__wasmReady?: boolean}).__wasmReady,
    boot: (window as unknown as {__wasmBootState?: string}).__wasmBootState,
    error: (window as unknown as {__wasmError?: string}).__wasmError,
  }));
  expect(state.ready).toBe(false);
  expect(state.boot).toBe('failed');
  expect(String(state.error)).toContain('404');

  fail = false;
  await page.locator('#boot-retry').click();
  await page.waitForFunction(
    () => (window as unknown as {__wasmReady?: boolean; __foldflyApp?: {stage: string}}).__wasmReady === true
      && (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper',
    null,
    {timeout: 30000},
  );
  await expect(page.locator('#start')).toBeVisible();
  await expect(page.locator('#boot-error')).toHaveCount(0);
});

test('统一气动：浏览器 WASM 入口拒绝异常投掷输入与损坏样本', async ({page}) => {
  await page.goto(BASE, {waitUntil: 'domcontentloaded'});
  await page.waitForFunction(
    () => (window as unknown as {__wasmReady?: boolean; __foldflyRunFixedSamples?: unknown}).__wasmReady === true
      && typeof (window as unknown as {__foldflyRunFixedSamples?: unknown}).__foldflyRunFixedSamples === 'function',
    null,
    {timeout: 30000},
  );
  const badSpec = {
    schema: 1,
    samples: [
      {id: 'bad-zero-speed', plane: 'dart', paper: 'a4', gsm: 80, grade: 'copy', adjustments: {}, angle: 20, speed: 0, wind: 0, crosswind: 0},
      {id: 'bad-negative-speed', plane: 'dart', paper: 'a4', gsm: 80, grade: 'copy', adjustments: {}, angle: 20, speed: -1, wind: 0, crosswind: 0},
      {id: 'bad-crosswind', plane: 'dart', paper: 'a4', gsm: 80, grade: 'copy', adjustments: {}, angle: 20, speed: 15, wind: 0, crosswind: 4.5},
      {id: 'bad-plane', plane: 'no-such-plane', paper: 'a4', gsm: 80, grade: 'copy', adjustments: {}, angle: 20, speed: 15, wind: 0, crosswind: 0},
    ],
  };
  const output = await page.evaluate(
    (input) => JSON.parse((window as unknown as {__foldflyRunFixedSamples: (s: string) => string}).__foldflyRunFixedSamples(input)),
    JSON.stringify(badSpec),
  ) as {model: string; samples: Array<{id: string; ok: boolean; error?: string}>};
  expect(output.model).toBe('legacy-empirical-v7');
  expect(output.samples.map(s => s.id)).toEqual(['bad-zero-speed', 'bad-negative-speed', 'bad-crosswind', 'bad-plane']);
  for (const sample of output.samples) {
    expect(sample.ok, `${sample.id} must be rejected`).toBe(false);
    expect(sample.error, `${sample.id} must carry a reason`).toBeTruthy();
  }
  expect(output.samples[0].error).toContain('无效的投掷参数');
  expect(output.samples[1].error).toContain('无效的投掷参数');
  expect(output.samples[2].error).toContain('侧风必须在 ±4 m/s 内');
  expect(output.samples[3].error).toContain('unknown plane');

  const malformed = await page.evaluate(
    () => (window as unknown as {__foldflyRunFixedSamples: (s: string) => string}).__foldflyRunFixedSamples('{not valid json'),
  );
  expect(JSON.parse(malformed).error).toBeTruthy();
});

test('统一气动：真实入口加载占位、折叠到投掷与帧间表现', async ({page}) => {
  await page.addInitScript(() => sessionStorage.setItem('fly-rate', '1'));
  await page.route('**/main.wasm', async route => {
    await new Promise(resolve => setTimeout(resolve, 300));
    await route.continue();
  });
  const errors: string[] = [];
  page.on('pageerror', error => errors.push(String(error)));
  const started = Date.now();
  await page.goto(BASE, {waitUntil: 'domcontentloaded'});
  await expect(page.locator('#boot-status')).toBeVisible();
  await expect(page.locator('#boot-status')).toContainText('正在载入');
  await page.waitForFunction(
    () => (window as unknown as {__wasmReady?: boolean; __foldflyApp?: {stage: string}}).__wasmReady === true
      && (window as unknown as {__foldflyApp?: {stage: string}}).__foldflyApp?.stage === 'paper',
    null,
    {timeout: 30000},
  );
  const loadMs = Date.now() - started;
  await expect(page.locator('#boot-status')).toHaveCount(0);

  await page.locator('#start').click();
  await page.locator('#finish-fold').click();
  await page.locator('#next').click();
  await expect(page.locator('#throw')).toBeVisible();
  await page.evaluate(() => {
    const target = window as unknown as {__frameSamples?: number[]};
    target.__frameSamples = [];
    let last = performance.now();
    const tick = () => {
      const now = performance.now();
      target.__frameSamples!.push(now - last);
      last = now;
      if (target.__frameSamples!.length < 600) requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  });
  await page.locator('#throw').click();
  await expect(page.locator('.flight-status')).toContainText('试飞完成', {timeout: 20000});
  const frames = await page.evaluate(() => {
    const list = ((window as unknown as {__frameSamples?: number[]}).__frameSamples ?? []).slice(1);
    const sorted = [...list].sort((a, b) => a - b);
    return {
      count: list.length,
      p95: sorted[Math.floor(sorted.length * 0.95)] ?? 0,
      max: sorted[sorted.length - 1] ?? 0,
    };
  });
  console.log(`[solver-unify] loadMs=${loadMs} frameCount=${frames.count} p95=${frames.p95.toFixed(1)}ms max=${frames.max.toFixed(1)}ms`);
  expect(frames.count).toBeGreaterThan(5);
  expect(frames.max).toBeLessThan(1000);
  expect(errors).toEqual([]);
});
