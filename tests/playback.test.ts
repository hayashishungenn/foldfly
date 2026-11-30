import {it,expect} from 'vitest';
import {playback} from '../src/game/playback';
import type {Sample} from '../src/aero/integrator';
import {simulate} from '../src/aero/integrator';
import {extract} from '../src/aero/extract';
import {replay} from '../src/fold/engine';
import {papers} from '../src/paper/papers';
const f={samples:[{t:0,x:0,y:1,pitch:0},{t:1,x:10,y:3,pitch:1},{t:2,x:20,y:0,pitch:0}],distance:20,duration:2,height:3,landed:true};
it('实时插值且落地前不结算',()=>{expect(playback(f,.5)).toEqual({sample:{t:.5,x:5,y:2,pitch:.5},finished:false,height:2});expect(playback(f,3).finished).toBe(true);expect(playback(f,3).sample.x).toBe(20)});
it('落地结算使用积分器的精确最高点，而不是稀疏采样中的近似',()=>{
 const high={...f,height:3.12};
 expect(playback(high,1).height).toBe(3);
 expect(playback(high,2).height).toBe(3.12);
});
it('积分轨迹保存最高点，播放到峰值时高度与最终结算一致',()=>{
 const a=extract(replay(papers[0],6),80);
 for(const angle of [0,20,45,75]){
  const flight=simulate(a,{angle,speed:20,wind:0});
  const peak=flight.samples.reduce((highest,p)=>p.y>highest.y?p:highest);
  expect(peak.y).toBe(flight.height);
  expect(playback(flight,peak.t).height).toBe(flight.height);
  expect(flight.samples.every((p,i)=>i===0||p.t>flight.samples[i-1].t)).toBe(true);
 }
});

it('回放插值保留侧向漂移', () => {
  const withCrosswind = {...f, samples: f.samples.map(sample => ({...sample, z: -3 * sample.t}))};
  expect(playback(withCrosswind, 0.5).sample.z).toBe(-1.5);
  expect(playback(withCrosswind, 2).sample.z).toBe(-6);
});

it('二分回放与朴素实现逐位一致(G5c)', () => {
  const a = extract(replay(papers[0], 6), 80);
  const flight = simulate(a, {angle: 24, speed: 22, wind: -2});
  const naive = (time: number) => {
    const t = Math.max(0, Math.min(time, flight.duration));
    const samples = flight.samples;
    const end = samples.findIndex(p => p.t >= t);
    const b = samples[end < 0 ? samples.length - 1 : end];
    const idx = Math.max(0, end - 1);
    const a2 = samples[idx];
    const u = b.t === a2.t ? 0 : (t - a2.t) / (b.t - a2.t);
    const sample: Sample = {t, x: a2.x + (b.x - a2.x) * u, y: a2.y + (b.y - a2.y) * u, pitch: a2.pitch + (b.pitch - a2.pitch) * u};
    if (a2.z !== undefined || b.z !== undefined) sample.z = (a2.z ?? 0) + ((b.z ?? 0) - (a2.z ?? 0)) * u;
    const finished = t >= flight.duration;
    return {sample, finished, height: finished ? flight.height : Math.max(sample.y, ...samples.filter(p => p.t <= t).map(p => p.y))};
  };
  for (let i = 0; i <= 40; i++) {
    const t = (flight.duration * i) / 40;
    expect(playback(flight, t)).toEqual(naive(t));
  }
});
