import {performance} from 'node:perf_hooks';
import {replay} from './src/fold/engine';
import {papers} from './src/paper/papers';
import {planes} from './src/fold/planes';
import {extract} from './src/aero/extract';
import {buildRigidBody, defaultEnvironment3D, initialState3D, simulate3D} from './src/aero/flight3d';
import {defaultEnvironment} from './src/aero/solver';
import {DEFAULT_TRIM} from './src/paper/trim';
import type {Throw3D} from './src/aero/flight3d';
const sheet=papers[0], prog=planes.suzanne.steps, st=replay(sheet,prog.length,prog), a=extract(st,100);
const env=defaultEnvironment3D(defaultEnvironment());
const body=buildRigidBody(st,sheet,prog,100,a,DEFAULT_TRIM);
const thr:Throw3D={speed:28,heading:0,elevation:5,roll:0,omegaPitch:0,omegaYaw:0,omegaRoll:0,height:1.5};
const run=()=>simulate3D(initialState3D(thr,body.inertia,env),body.exposed,a,body.inertia,env);
for(let i=0;i<3;i++) run();
let best=Infinity;
for(let b=0;b<5;b++){const t=performance.now();for(let i=0;i<10;i++)run();best=Math.min(best,(performance.now()-t)/10);}
const f=run();
console.log(JSON.stringify({simulate3DOneMs:Number(best.toFixed(4)),samples:f.samples.length,duration:f.duration}));
