// Frozen TypeScript baseline runner for tests/fixed-samples/samples.json.
// Used only as a historical reference for cross-entry comparison during the
// Go migration; it is not part of the production application.
import fs from 'node:fs';
import {planes} from '../src/fold/planes';
import {replay} from '../src/fold/engine';
import {adjustProgram} from '../src/fold/adjustments';
import {papers} from '../src/paper/papers';
import {extract} from '../src/aero/extract';
import {simulate} from '../src/aero/integrator';
import {materialProfile, type PaperGradeId} from '../src/paper/material';

type Offset = {ax: number; ay: number; bx: number; by: number};
type SampleSpec = {
  id: string; plane: string; paper: string; gsm: number; grade?: string;
  adjustments?: Record<string, Offset>; angle: number; speed: number; wind: number; crosswind: number;
};
type Spec = {schema: number; samples: SampleSpec[]};

const specPath = process.argv[2] ?? 'tests/fixed-samples/samples.json';
const spec = JSON.parse(fs.readFileSync(specPath, 'utf8')) as Spec;
const out = {schema: 1, model: 'legacy-empirical-v7', samples: [] as unknown[]};

for (const s of spec.samples) {
  const plane = (planes as Record<string, {steps: Parameters<typeof adjustProgram>[0]}>)[s.plane];
  if (!plane) throw new Error(`unknown plane ${s.plane}`);
  const paper = papers.find(p => p.id === s.paper);
  if (!paper) throw new Error(`unknown paper ${s.paper}`);
  const steps = adjustProgram(plane.steps, s.adjustments ?? {});
  const state = replay(paper, steps.length, steps);
  const aero = extract(state, s.gsm);
  const grade = (s.grade ?? 'copy') as PaperGradeId;
  const options = grade === 'copy' ? {} : {material: materialProfile(grade, s.gsm)};
  const flight = simulate(aero, {angle: s.angle, speed: s.speed, wind: s.wind, crosswind: s.crosswind}, options);
  const samples = flight.samples.map(sm => ({
    t: sm.t, x: sm.x, y: sm.y, pitch: sm.pitch, z: sm.z ?? 0, psi: sm.psi ?? 0, phi: sm.phi ?? 0,
    vx: sm.vx ?? 0, vy: sm.vy ?? 0, vz: sm.vz ?? 0,
    alpha: sm.alpha ?? 0, beta: sm.beta ?? 0, airSpeed: sm.airSpeed ?? 0,
    q: sm.q ?? 0, cl: sm.cl ?? 0, cd: sm.cd ?? 0,
    ax: sm.ax ?? 0, ay: sm.ay ?? 0, az: sm.az ?? 0,
  }));
  out.samples.push({
    id: s.id, ok: true, distance: flight.distance, duration: flight.duration,
    height: flight.height, drift: flight.drift ?? 0, landed: flight.landed,
    sampleCount: samples.length, samples,
  });
}
console.log(JSON.stringify(out, null, 2));
