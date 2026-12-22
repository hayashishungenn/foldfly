// Compare two sim-samples JSON outputs field by field.
// Usage: node scripts/compare-sim-samples.cjs <a.json> <b.json> [tolerance]
'use strict';
const fs = require('node:fs');

const [, , pathA, pathB, tolArg] = process.argv;
if (!pathA || !pathB) {
  console.error('usage: node scripts/compare-sim-samples.cjs <a.json> <b.json> [tolerance]');
  process.exit(2);
}
const tol = tolArg === undefined ? 1e-8 : Number(tolArg);
if (!Number.isFinite(tol) || tol < 0) {
  console.error('invalid tolerance:', tolArg);
  process.exit(2);
}
const a = JSON.parse(fs.readFileSync(pathA, 'utf8'));
const b = JSON.parse(fs.readFileSync(pathB, 'utf8'));
const byId = new Map(b.samples.map(s => [s.id, s]));
const scalarFields = ['distance', 'duration', 'height', 'drift'];
const sampleFields = ['t', 'x', 'y', 'pitch', 'z', 'psi', 'phi', 'vx', 'vy', 'vz', 'alpha', 'beta', 'airSpeed', 'q', 'cl', 'cd', 'ax', 'ay', 'az'];
let failures = 0;
let maxScalar = 0;
let maxSample = 0;
let maxSampleField = '';
for (const sa of a.samples) {
  const sb = byId.get(sa.id);
  if (!sb) {
    console.error(`missing sample in B: ${sa.id}`);
    failures++;
    continue;
  }
  if (!sa.ok || !sb.ok) {
    console.error(`sample failed: ${sa.id} (a.ok=${sa.ok}, b.ok=${sb.ok})`);
    failures++;
    continue;
  }
  if (sa.landed !== sb.landed) {
    console.error(`landed mismatch: ${sa.id} ${sa.landed} vs ${sb.landed}`);
    failures++;
  }
  for (const f of scalarFields) {
    const d = Math.abs((sa[f] ?? 0) - (sb[f] ?? 0));
    if (d > maxScalar) maxScalar = d;
    if (!(d <= tol)) {
      console.error(`scalar mismatch: ${sa.id}.${f} a=${sa[f]} b=${sb[f]} diff=${d.toExponential(3)}`);
      failures++;
    }
  }
  if (sa.sampleCount !== sb.sampleCount) {
    console.error(`sampleCount mismatch: ${sa.id} a=${sa.sampleCount} b=${sb.sampleCount}`);
    failures++;
    continue;
  }
  if (!Array.isArray(sa.samples) || !Array.isArray(sb.samples)) continue;
  for (let i = 0; i < sa.samples.length; i++) {
    for (const f of sampleFields) {
      const va = sa.samples[i][f] ?? 0;
      const vb = sb.samples[i][f] ?? 0;
      const d = Math.abs(va - vb);
      if (d > maxSample) { maxSample = d; maxSampleField = `${sa.id}[${i}].${f}`; }
      if (!(d <= tol)) {
        console.error(`sample mismatch: ${sa.id}[${i}].${f} a=${va} b=${vb} diff=${d.toExponential(3)}`);
        failures++;
        if (failures > 20) { console.error('too many failures; stopping'); process.exit(1); }
      }
    }
  }
}
if (byId.size !== a.samples.length) {
  console.error(`sample set size mismatch: a=${a.samples.length} b=${b.samples.length}`);
  failures++;
}
console.log(`compared ${a.samples.length} samples, tol=${tol}: maxScalarDiff=${maxScalar.toExponential(3)} maxSampleDiff=${maxSample.toExponential(3)} (${maxSampleField || 'none'}) failures=${failures}`);
process.exit(failures === 0 ? 0 : 1);
