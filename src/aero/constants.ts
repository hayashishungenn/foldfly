/**
 * 气动/积分共享物理与采样常数(P2-1)。
 *
 * 纯逻辑模块:只导出数字,无 import。替换必须逐字保持原浮点表达式与运算顺序;
 * 经验公式系数属于 empirical.ts,不在此处集中,以免被误认为可调物理常数。
 */

export const GRAVITY = 9.81;
export const AIR_DENSITY = 1.225;
export const AIR_KINEMATIC_VISCOSITY = 1.511e-5;
/** 历史皮肤摩擦下界口径,与 AIR_KINEMATIC_VISCOSITY 不同,禁止统一。 */
export const SKIN_FRICTION_VISCOSITY = 1.5e-5;

export const GAMEPLAY_STEPS_PER_SECOND = 240;
export const HEIGHT_MOMENT_STEPS_PER_SECOND = 480;
export const REFERENCE_STEPS_PER_SECOND = 960;
export const COARSE_CONVERGENCE_STEPS_PER_SECOND = 120;
export const MIN_STEPS_PER_SECOND = 60;
export const MAX_STEPS_PER_SECOND = 1920;
export const TELEMETRY_SAMPLES_PER_SECOND = 30;
export const MAX_FLIGHT_SECONDS = 60;
export const LAUNCH_HEIGHT_M = 1.5;
