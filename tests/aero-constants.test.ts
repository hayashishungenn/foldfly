import {describe, it, expect} from 'vitest';
import {
  AIR_DENSITY, AIR_KINEMATIC_VISCOSITY, COARSE_CONVERGENCE_STEPS_PER_SECOND,
  GAMEPLAY_STEPS_PER_SECOND, GRAVITY, HEIGHT_MOMENT_STEPS_PER_SECOND,
  LAUNCH_HEIGHT_M, MAX_FLIGHT_SECONDS, MAX_STEPS_PER_SECOND, MIN_STEPS_PER_SECOND,
  REFERENCE_STEPS_PER_SECOND, SKIN_FRICTION_VISCOSITY, TELEMETRY_SAMPLES_PER_SECOND,
} from '../src/aero/constants';
import {defaultEnvironment} from '../src/aero/solver';
import {FLIGHT_MODEL_VERSION} from '../src/aero/integrator';

describe('气动常数单一来源(P2-1)', () => {
  it('物理常数与采样契约逐字保持基线值', () => {
    expect(GRAVITY).toBe(9.81);
    expect(AIR_DENSITY).toBe(1.225);
    expect(AIR_KINEMATIC_VISCOSITY).toBe(1.511e-5);
    expect(SKIN_FRICTION_VISCOSITY).toBe(1.5e-5);
    expect(SKIN_FRICTION_VISCOSITY).not.toBe(AIR_KINEMATIC_VISCOSITY);
    expect(MIN_STEPS_PER_SECOND).toBe(60);
    expect(COARSE_CONVERGENCE_STEPS_PER_SECOND).toBe(120);
    expect(GAMEPLAY_STEPS_PER_SECOND).toBe(240);
    expect(HEIGHT_MOMENT_STEPS_PER_SECOND).toBe(480);
    expect(REFERENCE_STEPS_PER_SECOND).toBe(960);
    expect(MAX_STEPS_PER_SECOND).toBe(1920);
    expect(TELEMETRY_SAMPLES_PER_SECOND).toBe(30);
    expect(MAX_FLIGHT_SECONDS).toBe(60);
    expect(LAUNCH_HEIGHT_M).toBe(1.5);
  });

  it('默认环境与版本纪律没有借常数集中漂移', () => {
    const env = defaultEnvironment();
    expect(env.density).toBe(AIR_DENSITY);
    expect(env.kinematicViscosity).toBe(AIR_KINEMATIC_VISCOSITY);
    expect(FLIGHT_MODEL_VERSION).toBe(6);
  });
});
