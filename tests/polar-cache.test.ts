import {describe, it, expect} from 'vitest';
import {papers} from '../src/paper/papers';
import {planes} from '../src/fold/planes';
import {replay} from '../src/fold/engine';
import {extract} from '../src/aero/extract';
import {simulate} from '../src/aero/integrator';
import {materialProfile} from '../src/paper/material';
import {effectiveCoefficients, computeAeroPolar, analyzeTrajectoryPhases, sweepLaunchAngles} from '../src/aero/polar';

const sheet = papers[0];
const program = planes.suzanne.steps;
const state = replay(sheet, program.length, program);
const aero = extract(state, 100);
const launch = {angle: 10, speed: 24, wind: 0};
const flight = simulate(aero, launch);

describe('气动缓存键隔离(G5b)', () => {
  it('求解器上下文按阻力模型/材质/折痕质量分别缓存', () => {
    const base = effectiveCoefficients(0.1, aero, 12);
    expect(effectiveCoefficients(0.1, aero, 12)).toEqual(base);
    expect(effectiveCoefficients(0.1, aero, 12, {dragModel: 'skin-friction'})).not.toEqual(base);
    expect(effectiveCoefficients(0.1, aero, 12, {material: materialProfile('news', 100)})).not.toEqual(base);
    expect(effectiveCoefficients(0.1, aero, 12, {legacyQualityChannel: true, foldQuality: 0.4})).not.toEqual(
      effectiveCoefficients(0.1, aero, 12, {legacyQualityChannel: true, foldQuality: 0.9}),
    );
  });

  it('极曲线按风与配置隔离,同输入命中缓存', () => {
    const base = computeAeroPolar(aero, 0);
    expect(computeAeroPolar(aero, 0)).toBe(base);
    expect(computeAeroPolar(aero, 2)).not.toBe(base);
    expect(computeAeroPolar(aero, 0, {dragModel: 'skin-friction'})).not.toBe(base);
  });

  it('阶段分析与角度扫描键包含侧风/种子/调校/折痕质量', () => {
    const base = analyzeTrajectoryPhases(flight, aero, launch);
    expect(analyzeTrajectoryPhases(flight, aero, launch)).toBe(base);
    expect(analyzeTrajectoryPhases(flight, aero, {...launch, crosswind: 2})).not.toBe(base);
    expect(analyzeTrajectoryPhases(flight, aero, launch, {windSeed: 7})).not.toBe(base);
    expect(analyzeTrajectoryPhases(flight, aero, launch, {trim: {dihedralLeft: 10}})).not.toBe(base);
    const sweep = sweepLaunchAngles(aero, 20, 0);
    expect(sweepLaunchAngles(aero, 20, 0)).toBe(sweep);
    expect(sweepLaunchAngles(aero, 20, 0, {crosswind: 2})).not.toBe(sweep);
  });
});
