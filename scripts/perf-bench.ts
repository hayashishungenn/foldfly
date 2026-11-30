import {performance} from 'node:perf_hooks';
import {readFileSync} from 'node:fs';
import {extract} from '../src/aero/extract';
import {simulate, FLIGHT_MODEL_VERSION} from '../src/aero/integrator';
import {analyzeFlight} from '../src/aero/diagnostics';
import {playback} from '../src/game/playback';
import {replay} from '../src/fold/engine';
import {papers} from '../src/paper/papers';
import {planes} from '../src/fold/planes';
import {materialProfile} from '../src/paper/material';

/**
 * Phase 07 G6c 性能基准:纯引擎墙上时钟(不含渲染与 DOM)。
 * 运行:`npm run perf-bench`;`npm run perf-bench -- docs/PERF-BASELINE.json` 与基线比较。
 * 每批连续执行 N 次并取多批最小值,摊销计时分辨率与调度噪声;固定输入,不同机器/负载不可横向比较。
 */
const BATCHES = 7;
const sheet = papers[0];
const states = Object.values(planes).map(def => ({def, state: replay(sheet, def.steps.length, def.steps)}));
const aero = extract(replay(sheet, planes.dart.steps.length, planes.dart.steps), 80);
const throwInput = {angle: 20, speed: 20, wind: 0, crosswind: 1.5};
const options = {material: materialProfile('copy', 80), windSeed: 42};

function benchMs(batchSize: number, run: () => void): number {
  let best = Infinity;
  for (let batch = 0; batch < BATCHES; batch++) {
    const start = performance.now();
    for (let i = 0; i < batchSize; i++) run();
    best = Math.min(best, (performance.now() - start) / batchSize);
  }
  return Number(best.toFixed(4));
}

const replayAll = () => {
  for (const {def} of states) replay(sheet, def.steps.length, def.steps);
};
const extractAll = () => {
  for (const {state} of states) extract(state, 80);
};
const sweepAll = () => {
  for (const {state} of states) simulate(extract(state, 80), throwInput, options);
};
const flight = simulate(aero, throwInput, options);
const playbackAll = () => {
  for (let i = 0; i <= 60; i++) playback(flight, (flight.duration * i) / 60);
};

const result = {
  modelVersion: FLIGHT_MODEL_VERSION,
  node: process.version,
  platform: `${process.platform}/${process.arch}`,
  batches: BATCHES,
  samples: flight.samples.length,
  replayAllPlanesMs: benchMs(20, replayAll),
  extractAllPlanesMs: benchMs(20, extractAll),
  extractAndSimulateAllPlanesMs: benchMs(8, sweepAll),
  simulateOneMs: benchMs(50, () => simulate(aero, throwInput, options)),
  analyzeOneMs: benchMs(50, () => analyzeFlight(flight, aero, throwInput, null)),
  playbackFrameMs: benchMs(20, playbackAll) / 61,
};
result.playbackFrameMs = Number(result.playbackFrameMs.toFixed(4));
console.log(`FoldFly 性能基准(模型 v${result.modelVersion},${result.node} ${result.platform},每批取 ${BATCHES} 批最小值)`);
for (const [key, value] of Object.entries(result)) {
  if (!['modelVersion', 'node', 'platform', 'batches'].includes(key)) console.log(`${key.padEnd(30)} ${value}`);
}

const baselinePath = process.argv[2];
if (baselinePath) {
  const baseline = JSON.parse(readFileSync(baselinePath, 'utf8')) as Record<string, number>;
  let worst = 0;
  let worstKey = '';
  for (const key of ['replayAllPlanesMs', 'extractAllPlanesMs', 'extractAndSimulateAllPlanesMs', 'simulateOneMs', 'analyzeOneMs', 'playbackFrameMs']) {
    const before = baseline[key];
    const after = (result as unknown as Record<string, number>)[key];
    if (typeof before !== 'number' || !(before > 0)) continue;
    const ratio = after / before;
    if (ratio > worst) {worst = ratio; worstKey = key;}
  }
  console.log(`相对基线最大回退 ${worstKey || '—'} ${((worst - 1) * 100).toFixed(1)}%`);
  console.log('注:本机无代码变动的连续运行波动可达 ±20%,该比值仅作趋势提示;发布门禁以锚点、全量测试与 P-01 固定工况为准。');
}
