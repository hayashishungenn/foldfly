import type {Flight,Sample} from '../aero/integrator';

const prefixMaxCache = new WeakMap<Flight, number[]>();

/** 采样按时间递增:二分定位,避免每帧 filter/map 全数组。 */
function upperIndex(samples: readonly Sample[], time: number): number {
  let lo = 0;
  let hi = samples.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (samples[mid].t <= time) lo = mid + 1;
    else hi = mid;
  }
  return lo - 1;
}

function lowerIndex(samples: readonly Sample[], time: number): number {
  let lo = 0;
  let hi = samples.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (samples[mid].t < time) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

function prefixMax(flight: Flight): number[] {
  let cache = prefixMaxCache.get(flight);
  if (!cache) {
    cache = [];
    let max = -Infinity;
    for (const sample of flight.samples) {
      max = Math.max(max, sample.y);
      cache.push(max);
    }
    prefixMaxCache.set(flight, cache);
  }
  return cache;
}

export function playback(flight:Flight,time:number):{sample:Sample;finished:boolean;height:number}{
 const t=Math.max(0,Math.min(time,flight.duration));
 const samples=flight.samples;
 const last=upperIndex(samples,t);
 const end=Math.min(samples.length-1,Math.max(0,last+1));
 const b=samples[end],a=samples[Math.max(0,last)];
 const u=b.t===a.t?0:(t-a.t)/(b.t-a.t);
 const sample: Sample = {t,x:a.x+(b.x-a.x)*u,y:a.y+(b.y-a.y)*u,pitch:a.pitch+(b.pitch-a.pitch)*u};
 if (a.z !== undefined || b.z !== undefined) {
  const startZ = a.z ?? 0;
  sample.z = startZ + ((b.z ?? 0) - startZ) * u;
 }
 const finished=t>=flight.duration;
 const height=finished?flight.height:Math.max(sample.y,last<0?-Infinity:prefixMax(flight)[Math.min(last,prefixMax(flight).length-1)]);
 return {sample,finished,height};
}
/** Estimate air-relative speed from the surrounding trajectory samples. */
export function airSpeedAt(samples:readonly Sample[],time:number,wind:number):number {
 if(samples.length<2)return 0;
 const end=Math.max(1,Math.min(samples.length-1,lowerIndex(samples,time)));
 const a=samples[end-1],b=samples[end],dt=b.t-a.t;
 return dt>0?Math.hypot((b.x-a.x)/dt-wind,(b.y-a.y)/dt):0;
}
