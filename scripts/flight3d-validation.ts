/** 三维飞行独立验证矩阵(Phase 05 / 5.18):输出可复现的数值结果。 */
import {replay} from '../src/fold/engine';
import {papers} from '../src/paper/papers';
import {planes} from '../src/fold/planes';
import {extract} from '../src/aero/extract';
import {buildRigidBody, defaultEnvironment3D, initialState3D, simulate3D} from '../src/aero/flight3d';
import {defaultEnvironment} from '../src/aero/solver';
import {DEFAULT_TRIM} from '../src/paper/trim';
import type {Throw3D, Environment3D} from '../src/aero/flight3d';

const sheet = papers[0];
const program = planes.suzanne.steps;
const st = replay(sheet, program.length, program);
const aero = extract(st, 100);
const env: Environment3D = defaultEnvironment3D(defaultEnvironment());
const base: Throw3D = {speed: 28, heading: 0, elevation: 5, roll: 0, omegaPitch: 0, omegaYaw: 0, omegaRoll: 0, height: 1.5};
const run = (label: string, throwInput: Throw3D, environment = env, trim = DEFAULT_TRIM) => {
  const body = buildRigidBody(st, sheet, program, 100, aero, trim);
  const f = simulate3D(initialState3D(throwInput, body.inertia, environment), body.exposed, aero, body.inertia, environment);
  console.log(`${label.padEnd(22)} 距离=${f.horizontalDistance.toFixed(2)}m 侧偏=${f.lateralDrift.toFixed(2)}m 滞空=${f.duration.toFixed(2)}s 峰高=${f.maxHeight.toFixed(2)}m 盘旋=${f.turns.toFixed(3)}圈 触地=${f.contact.kind}`);
  return f;
};

console.log('=== FoldFly 三维飞行独立验证矩阵(模型 v1,实验性,非纪录成绩) ===');
run('对称/无风/水平', base);
run('右风 +3', base, {...env, wind: p => ({x: 0, y: 0, z: 3})});
run('左风 −3', base, {...env, wind: p => ({x: 0, y: 0, z: -3})});
run('上升气流 +2', base, {...env, wind: p => ({x: 0, y: 2, z: 0})});
run('下降气流 −2', base, {...env, wind: p => ({x: 0, y: -2, z: 0})});
run('15° 上反(左)', base, env, {...DEFAULT_TRIM, dihedralLeft: 15});
run('15° 上反(双翼)', base, env, {...DEFAULT_TRIM, dihedralLeft: 15, dihedralRight: 15});
run('初始横滚 30°', {...base, roll: 30});
run('初始偏航 20°', {...base, heading: 20});
run('初始偏航角速度 20°/s', {...base, omegaYaw: 20});
run('高速 28→', base);
run('低速 8', {...base, speed: 8});
run('大仰角 60°', {...base, elevation: 60});
run('高步长 480Hz', base, env, DEFAULT_TRIM);

const a = run('种子确定性 1', base);
const b = run('种子确定性 2', base);
console.log(`确定性:采样一致=${JSON.stringify(a.samples) === JSON.stringify(b.samples)}`);
const fast = simulate3D(initialState3D(base, buildRigidBody(st, sheet, program, 100, aero).inertia, env), buildRigidBody(st, sheet, program, 100, aero).exposed, aero, buildRigidBody(st, sheet, program, 100, aero).inertia, env, {hz: 480, sampleEvery: 16});
console.log(`收敛:240Hz 距离=${a.horizontalDistance.toFixed(3)}m 480Hz=${fast.horizontalDistance.toFixed(3)}m 差=${Math.abs(a.horizontalDistance - fast.horizontalDistance).toFixed(3)}m`);
