/**
 * G5 数据资产校验器:重跑导出 → 逐文件 SHA-256 比对 → 对照 G1 黄金夹具 → i18n 键/占位符逐键校验。
 * 用法:node scripts/verify-data-exports.cjs
 */
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const {execFileSync} = require('node:child_process');

const root = path.resolve(__dirname, '..');
const sha = (buf) => crypto.createHash('sha256').update(buf).digest('hex');
let failures = 0;
function fail(msg) { console.error(`FAIL ${msg}`); failures++; }
const eq = (a, b) => a.length === b.length && a.every((v, i) => v === b[i]);

function snapshot() {
  const out = {};
  for (const relDir of ['data/planes', 'data/i18n']) {
    const dir = path.join(root, relDir);
    if (!fs.existsSync(dir)) continue;
    for (const name of fs.readdirSync(dir).sort()) {
      if (!name.endsWith('.json')) continue;
      const rel = `${relDir}/${name}`;
      const buf = fs.readFileSync(path.join(root, rel));
      out[rel] = {bytes: buf.length, sha256: sha(buf)};
    }
  }
  return out;
}

function compareSnapshots(before, after, label) {
  for (const rel of [...new Set([...Object.keys(before), ...Object.keys(after)])].sort()) {
    if (!before[rel]) { fail(`${label}: new file ${rel}`); continue; }
    if (!after[rel]) { fail(`${label}: missing file ${rel}`); continue; }
    if (before[rel].sha256 !== after[rel].sha256) fail(`${label}: sha256 mismatch ${rel}`);
    if (before[rel].bytes !== after[rel].bytes) fail(`${label}: byte count mismatch ${rel}`);
  }
}

// 1. 重载自检:重跑导出( planes + i18n ),所有产物必须逐字节稳定。
const before = snapshot();
console.log('Reload self-check: re-running TS exporter…');
const cli = path.join(root, 'node_modules', 'vite-node', 'dist', 'cli.mjs');
execFileSync(process.execPath, [cli, 'scripts/export-planes.ts'], {cwd: root, stdio: 'inherit'});
const after = snapshot();
if (Object.keys(before).length === 0) {
  console.log('Note: no pre-existing exports; skipping before/after hash comparison.');
} else {
  compareSnapshots(before, after, 'reload');
}

// 2. 机型数据与 G1 夹具对照。
const goldenDir = path.join(root, 'tests', 'golden', 'v6');
const sigs = JSON.parse(fs.readFileSync(path.join(goldenDir, 'signatures.json'), 'utf8'));
const goldenIds = Object.keys(sigs).filter((id) => id !== '__designSample');
const goldenDirIds = fs.readdirSync(path.join(goldenDir, 'planes'))
  .filter((f) => f.endsWith('.steps.json')).map((f) => f.slice(0, -'.steps.json'.length)).sort();
if (!eq(goldenDirIds, [...goldenIds].sort())) fail('golden planes/*.steps.json id set differs from signatures.json');

let index;
try {
  index = JSON.parse(fs.readFileSync(path.join(root, 'data/planes/index.json'), 'utf8'));
} catch (err) {
  fail(`cannot read data/planes/index.json: ${err.message}`);
}
let stepCount = 0;
if (index) {
  if (!eq(index.planeIds, goldenIds)) fail(`plane id order mismatch: ${JSON.stringify(index.planeIds)} vs golden ${JSON.stringify(goldenIds)}`);
  if (!eq(index.planes.map((p) => p.id), goldenIds)) fail('index.planes id order mismatch');
  for (const id of goldenIds) {
    const goldenBuf = fs.readFileSync(path.join(goldenDir, 'planes', `${id}.steps.json`));
    const goldenSteps = JSON.parse(goldenBuf.toString('utf8'));
    const entry = index.planes.find((p) => p.id === id);
    if (!entry) { fail(`missing plane index entry ${id}`); continue; }
    stepCount += entry.stepCount;
    if (entry.stepCount !== goldenSteps.length) fail(`${id}: stepCount ${entry.stepCount} != golden ${goldenSteps.length}`);
    if (entry.programSignature !== sigs[id].programSignature) fail(`${id}: programSignature ${entry.programSignature} != golden ${sigs[id].programSignature}`);
    if (entry.fixtureSha256 !== sha(goldenBuf)) fail(`${id}: fixtureSha256 != golden steps bytes sha256`);
    const exported = fs.readFileSync(path.join(root, 'data/planes', entry.stepsFile || `${id}.steps.json`));
    if (sha(exported) !== entry.fixtureSha256) fail(`${id}: exported steps bytes sha256 != fixtureSha256`);
    if (!exported.equals(goldenBuf)) fail(`${id}: exported steps bytes differ from golden fixture`);
  }
}

// 3. i18n 键集合与占位符逐键校验(zh 键即中文源文案,en 为译文)。
const placeholderNames = (text) => [...String(text).matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
let zh = {}, en = {};
try { zh = JSON.parse(fs.readFileSync(path.join(root, 'data/i18n/zh.json'), 'utf8')); }
catch (err) { fail(`cannot read data/i18n/zh.json: ${err.message}`); }
try { en = JSON.parse(fs.readFileSync(path.join(root, 'data/i18n/en.json'), 'utf8')); }
catch (err) { fail(`cannot read data/i18n/en.json: ${err.message}`); }
const zhKeys = Object.keys(zh), enKeys = Object.keys(en);
if (!eq([...zhKeys].sort(), [...enKeys].sort())) {
  fail(`i18n key sets differ (zh=${zhKeys.length}, en=${enKeys.length})`);
}
let placeholderChecks = 0;
for (const key of new Set([...zhKeys, ...enKeys])) {
  placeholderChecks++;
  if (typeof zh[key] !== 'string' || typeof en[key] !== 'string') { fail(`i18n non-string value for ${key}`); continue; }
  if (!eq(placeholderNames(key), placeholderNames(en[key]))) {
    fail(`i18n placeholder mismatch for ${key}: zh={${placeholderNames(key).join(',')}} en={${placeholderNames(en[key]).join(',')}}`);
  }
  if (!eq(placeholderNames(key), placeholderNames(zh[key]))) {
    fail(`i18n zh placeholder mismatch for ${key}`);
  }
}

// 4. 汇总。
const totalBytes = Object.values(after).reduce((n, f) => n + f.bytes, 0);
for (const [rel, meta] of Object.entries(after).sort(([a], [b]) => a.localeCompare(b))) {
  console.log(`  ${rel}  ${meta.bytes}B  sha256=${meta.sha256}`);
}
if (failures) { console.error(`verify-data-exports: ${failures} failure(s)`); process.exit(1); }
console.log(`verify-data-exports: OK (${Object.keys(after).length} files, ${totalBytes}B; ` +
  `${goldenIds.length} planes / ${stepCount} steps; i18n ${zhKeys.length}/${enKeys.length} keys, ` +
  `${placeholderChecks} placeholder checks)`);
