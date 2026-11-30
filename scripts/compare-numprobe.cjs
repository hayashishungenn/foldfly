/** Compare G2 numeric probes: JS vs Go native vs Go wasm. */
const fs = require('node:fs');
const path = require('node:path');
const root = path.resolve(__dirname, '..');
const files = {
  js: path.join(root, 'tests/golden/g2-numeric/js.jsonl'),
  native: path.join(root, 'tests/golden/g2-numeric/native.jsonl'),
  wasm: path.join(root, 'tests/golden/g2-numeric/wasm.jsonl'),
};
const read = (f) => fs.readFileSync(f, 'utf8').trim().split('\n').map((l) => JSON.parse(l));
const js = read(files.js), native = read(files.native), wasm = read(files.wasm);
if (js.length !== native.length || js.length !== wasm.length) {
  console.error(`row count mismatch: js=${js.length} native=${native.length} wasm=${wasm.length}`);
  process.exit(1);
}
const buf = Buffer.alloc(8);
function ulps(a, b) {
  if (a === b) return 0;
  if (Number.isNaN(a) && Number.isNaN(b)) return 0;
  buf.writeDoubleLE(a); const ua = buf.readBigUInt64LE();
  buf.writeDoubleLE(b); const ub = buf.readBigUInt64LE();
  const s = (x) => (x >> 63n) !== 0n ? ~x + 1n : x;
  const diff = s(ua) >= s(ub) ? s(ua) - s(ub) : s(ub) - s(ua);
  return Number(diff);
}
const ops = ['pow', 'tanh', 'hypot'];
const report = {};
for (const op of ops) {
  const idx = js.map((r, i) => r.op === op ? i : -1).filter((i) => i >= 0);
  const compare = (other) => idx.reduce((acc, i) => {
    const d = Math.abs(js[i].result - other[i].result);
    return {abs: Math.max(acc.abs, d), ulp: Math.max(acc.ulp, ulps(js[i].result, other[i].result))};
  }, {abs: 0, ulp: 0});
  const n = compare(native), w = compare(wasm);
  report[op] = {
    samples: idx.length,
    jsVsNative: {maxAbsDiff: n.abs, maxUlpDiff: n.ulp},
    jsVsWasm: {maxAbsDiff: w.abs, maxUlpDiff: w.ulp},
    nativeVsWasm: {maxAbsDiff: Math.max(...idx.map((i) => Math.abs(native[i].result - wasm[i].result)))},
  };
}
fs.mkdirSync(path.join(root, 'tests/golden/g2-numeric'), {recursive: true});
fs.writeFileSync(path.join(root, 'tests/golden/g2-numeric/report.json'), JSON.stringify(report, null, 2) + '\n');
console.log(JSON.stringify(report, null, 2));
