#!/usr/bin/env node
/**
 * G12 go-cutover 预检（只校验、不删 TS、不打 tag）。
 *
 * 采集模式（CI 双基线作业使用）：
 *   node scripts/preflight-cutover.cjs --collect [--evidence-dir DIR] [--rollback-dir DIR] [--tag TAG]
 * 校验模式（cutover 前的独立门禁）：
 *   node scripts/preflight-cutover.cjs [--evidence-dir DIR] [--rollback-dir DIR] [--tag TAG]
 *
 * 检查四类证据是否齐备且互相一致：
 *   1. v6 tag / 回滚包说明（tag 可解析、文档说明存在；本机有回滚包时逐文件校验 MANIFEST）
 *   2. 30/30 e2e 结果文件（Playwright JSON reporter v2）
 *   3. 六锚点（冻结夹具 target 15/69.14/9/88/27.9/29.2，TS 与 Go 两侧报告逐条对应）
 *   4. v7 签名 / FNV 对照（v6→v7 签名、-f6-a7 键、UTF-16 FNV、MANIFEST 自哈希）
 */
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const {spawnSync} = require('node:child_process');

const root = path.resolve(__dirname, '..');
const DEFAULT_TAG = 'pre-go-baseline';
const TARGETS = [15, 69.14, 9, 88, 27.9, 29.2];
const ANCHOR_SHAPE = [
  ['dart', 'distance', 15],
  ['suzanne', 'distance', 69.14],
  ['suzanne', 'duration', 9],
  ['mach5', 'distance', 88],
  ['skyking', 'duration', 27.9],
  ['zerofighter', 'duration', 29.2],
];
const FILES = {
  baseline: 'v6-baseline.json',
  e2e: 'e2e-30.json',
  goE2e: 'go-e2e.json',
  v6Anchors: 'v6-calibrate.txt',
  v7Anchors: 'v7-calibrate.txt',
  manifest: 'evidence-manifest.json',
};
const DOCS = [
  ['docs/GO-PARITY.md', ['pre-go-baseline', 'foldfly-rollback/pre-go-baseline', '30/30', '不得删除', 'calibration-6.json']],
  ['docs/GO-REWRITE-PLAN.md', ['pre-go-baseline', '回滚包', 'go-cutover', '六锚点']],
  ['docs/GOVERNANCE.md', ['pre-go-baseline', '回滚包', '保留', '30/30']],
];

let failures = 0;
let warnings = 0;

function fail(msg) { console.error(`FAIL ${msg}`); failures++; }
function warn(msg) { console.warn(`WARN ${msg}`); warnings++; }
function ok(msg) { console.log(`OK ${msg}`); }
function sha(buf) { return crypto.createHash('sha256').update(buf).digest('hex'); }
// Golden fixtures are stored with LF bytes. On Windows a checkout with
// core.autocrlf=true materializes CRLF; canonicalize before comparing hashes.
function fixtureBytes(file) {
  const buf = fs.readFileSync(file);
  const text = buf.toString('utf8');
  return text.includes('\r\n') ? Buffer.from(text.replace(/\r\n/g, '\n'), 'utf8') : buf;
}
function readText(file) { return fs.readFileSync(file, 'utf8'); }
function readJson(file) {
  try { return JSON.parse(readText(file)); }
  catch (err) { fail(`cannot parse JSON ${path.relative(root, file)}: ${err.message}`); return null; }
}
function writeJson(file, value) {
  fs.mkdirSync(path.dirname(file), {recursive: true});
  fs.writeFileSync(file, `${JSON.stringify(value, null, 2)}\n`);
}
function run(cmd, args, opts = {}) {
  const res = spawnSync(cmd, args, {
    cwd: root,
    env: opts.env || process.env,
    encoding: 'utf8',
    maxBuffer: 64 * 1024 * 1024,
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  if (res.error) {
    fail(`cannot run ${cmd}: ${res.error.message}`);
    return {status: 1, stdout: '', stderr: ''};
  }
  return res;
}
function fnv1aUtf16(text) {
  // internal/compat/jsjson.FNV1aString: FNV-1a over UTF-16 code units, uint32.
  let h = 0x811c9dc5;
  for (let i = 0; i < text.length; i++) {
    h ^= text.charCodeAt(i);
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return h.toString(16).padStart(8, '0');
}
function gitCommit(tag) {
  const res = run('git', ['rev-parse', '--verify', `refs/tags/${tag}^{commit}`]);
  return res.status === 0 ? res.stdout.trim() : '';
}

function parseArgs(argv) {
  const out = {
    collect: false,
    tag: DEFAULT_TAG,
    evidenceDir: process.env.CUTOVER_EVIDENCE_DIR || path.join(root, 'build', 'cutover-evidence'),
    rollbackDir: process.env.FOLDFLY_ROLLBACK_DIR || path.join(path.dirname(root), 'foldfly-rollback', DEFAULT_TAG),
  };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '--collect') out.collect = true;
    else if (arg === '--tag' && argv[i + 1]) out.tag = argv[++i];
    else if (arg === '--evidence-dir' && argv[i + 1]) out.evidenceDir = path.resolve(root, argv[++i]);
    else if (arg === '--rollback-dir' && argv[i + 1]) out.rollbackDir = path.resolve(root, argv[++i]);
    else if (arg === '--help') {
      console.log('usage: node scripts/preflight-cutover.cjs [--collect] [--evidence-dir DIR] [--rollback-dir DIR] [--tag TAG]');
      process.exit(0);
    } else fail(`unknown option ${arg}`);
  }
  out.evidenceDir = path.resolve(root, out.evidenceDir);
  out.rollbackDir = path.resolve(root, out.rollbackDir);
  return out;
}

// --- collection -----------------------------------------------------------

function collect(opts) {
  fs.mkdirSync(opts.evidenceDir, {recursive: true});
  const commit = gitCommit(opts.tag);
  if (!commit) fail(`git tag ${opts.tag} is missing or has no commit`);

  const npmCmd = process.platform === 'win32' ? 'npm.cmd' : 'npm';
  const baseline = {
    schema: 'foldfly-v6-baseline/1',
    tag: opts.tag,
    commit,
    rollbackPackage: {
      path: opts.rollbackDir.replace(/\\/g, '/'),
      present: fs.existsSync(opts.rollbackDir),
      note: 'G0a 冻结包：dist/、package-lock.json、TOOLCHAIN.txt、COMMIT.txt、MANIFEST.sha256；tag 与包均不得删除',
    },
    docs: DOCS.map(([file]) => file.replace(/\\/g, '/')),
  };
  writeJson(path.join(opts.evidenceDir, FILES.baseline), baseline);

  const viteCli = path.join(root, 'node_modules', 'vite-node', 'dist', 'cli.mjs');
  const v6 = run(process.execPath, [viteCli, 'scripts/calibrate.ts']);
  if (v6.status !== 0) fail(`TS/v6 calibrate failed (exit ${v6.status}): ${v6.stderr.trim()}`);
  fs.writeFileSync(path.join(opts.evidenceDir, FILES.v6Anchors), v6.stdout);

  const v7 = run('go', ['run', './cmd/tools/calibrate']);
  if (v7.status !== 0) fail(`Go/v7 calibrate failed (exit ${v7.status}): ${v7.stderr.trim()}`);
  fs.writeFileSync(path.join(opts.evidenceDir, FILES.v7Anchors), v7.stdout);

  const e2ePath = path.join(opts.evidenceDir, FILES.e2e);
  const e2e = run(process.execPath, [path.join(root, 'node_modules', '@playwright', 'test', 'cli.js'),
    'test', '--config=playwright.config.ts', '--reporter=json'], {
    env: {...process.env, PLAYWRIGHT_JSON_OUTPUT_FILE: e2ePath},
  });
  if (e2e.status !== 0) fail(`legacy 30-path e2e failed (exit ${e2e.status}): ${e2e.stderr.trim()}`);
  if (e2e.stdout || e2e.stderr) {
    fs.writeFileSync(path.join(opts.evidenceDir, 'e2e-30.log'), `${e2e.stdout}${e2e.stderr}`);
  }

  // Go business-path evidence (taskbook A07/A08): the Go wasm suite is
  // collected into its own file so legacy30 and Go30 can never substitute
  // for each other. The app must be built first (make build-app) so the
  // evidence pins a real ./cmd/foldflyapp artifact.
  const goBuild = run('go', ['build', '-trimpath', '-ldflags=-s -w', '-o', 'cmd/foldflyapp/web/main.wasm', './cmd/foldflyapp'], {
    env: {...process.env, GOOS: 'js', GOARCH: 'wasm'},
  });
  if (goBuild.status !== 0) fail(`Go wasm build failed (exit ${goBuild.status}): ${goBuild.stderr.trim()}`);
  const goE2ePath = path.join(opts.evidenceDir, FILES.goE2e);
  const goE2e = run(process.execPath, [path.join(root, 'node_modules', '@playwright', 'test', 'cli.js'),
    'test', '--config=playwright.g11.config.ts', '--reporter=json'], {
    env: {...process.env, PLAYWRIGHT_JSON_OUTPUT_FILE: goE2ePath},
  });
  if (goE2e.status !== 0) fail(`Go e2e suite failed (exit ${goE2e.status}): ${goE2e.stderr.trim()}`);
  if (goE2e.stdout || goE2e.stderr) {
    fs.writeFileSync(path.join(opts.evidenceDir, 'go-e2e.log'), `${goE2e.stdout}${goE2e.stderr}`);
  }
  let wasmSha256 = '';
  try { wasmSha256 = sha(fs.readFileSync(path.join(root, 'cmd', 'foldflyapp', 'web', 'main.wasm'))); }
  catch (err) { fail(`cannot hash Go wasm artifact: ${err.message}`); }

  const files = [FILES.baseline, FILES.v6Anchors, FILES.v7Anchors, FILES.e2e, FILES.goE2e];
  const manifest = {
    schema: 'foldfly-cutover-evidence/2',
    collectedAt: new Date().toISOString(),
    tag: opts.tag,
    commit,
    candidateSha: commit,
    wasmSha256,
    toolchain: {go: run('go', ['version']).stdout.trim(), node: process.version},
    suites: {legacy30: FILES.e2e, go: FILES.goE2e},
    files: files.map((rel) => {
      const buf = fs.readFileSync(path.join(opts.evidenceDir, rel));
      return {path: rel, bytes: buf.length, sha256: sha(buf)};
    }),
  };
  writeJson(path.join(opts.evidenceDir, FILES.manifest), manifest);
  console.log(`Collected cutover evidence in ${path.relative(root, opts.evidenceDir) || '.'}`);
}

// --- validation -----------------------------------------------------------

function validateDocs() {
  for (const [file, needles] of DOCS) {
    let text;
    try { text = readText(path.join(root, file)); }
    catch (err) { fail(`missing baseline document ${file}: ${err.message}`); continue; }
    for (const needle of needles) {
      if (!text.includes(needle)) fail(`${file} missing cutover note: ${needle}`);
    }
  }
}

function validateRollback(opts, baseline) {
  for (const file of baseline.docs || []) {
    if (!fs.existsSync(path.join(root, file))) fail(`baseline doc recorded but missing: ${file}`);
  }
  const dir = opts.rollbackDir;
  if (!fs.existsSync(dir)) {
    if (baseline.rollbackPackage && baseline.rollbackPackage.present) {
      fail(`rollback package recorded as present but missing at ${dir} (G0a 规定 tag 与包任何时点不得删除;用 git worktree 从 ${opts.tag} 重建, 或经 --rollback-dir/FOLDFLY_ROLLBACK_DIR 指向已挂载路径)`);
    } else {
      warn(`rollback package not mounted at ${dir}; tag + documented description checked only`);
    }
    return;
  }
  if (!baseline.rollbackPackage || !baseline.rollbackPackage.present) {
    fail(`rollback package present at ${dir} but evidence says absent`);
  }
  for (const rel of ['COMMIT.txt', 'TOOLCHAIN.txt', 'package-lock.json', 'dist/index.html']) {
    if (!fs.existsSync(path.join(dir, rel))) fail(`rollback package missing ${rel}`);
  }
  const commitFile = path.join(dir, 'COMMIT.txt');
  if (fs.existsSync(commitFile) && readText(commitFile).trim() !== baseline.commit) {
    fail('rollback COMMIT.txt != v6 tag commit');
  }
  const toolchain = path.join(dir, 'TOOLCHAIN.txt');
  if (fs.existsSync(toolchain)) {
    const text = readText(toolchain);
    for (const needle of ['go1.27.4', 'v26.13.1', '11.20.0']) {
      if (!text.includes(needle)) fail(`rollback TOOLCHAIN.txt missing ${needle}`);
    }
  }
  const list = path.join(dir, 'MANIFEST.sha256');
  if (!fs.existsSync(list)) { fail('rollback MANIFEST.sha256 missing'); return; }
  const lines = readText(list).split(/\r?\n/).filter(Boolean);
  if (lines.length < 5) fail(`rollback MANIFEST.sha256 has only ${lines.length} entries`);
  for (const line of lines) {
    const match = line.match(/^([0-9a-f]{64})\s+\*?\.?\/?(.+)$/i);
    if (!match) { fail(`malformed rollback manifest line: ${line}`); continue; }
    const rel = match[2];
    const file = path.join(dir, rel);
    if (!fs.existsSync(file)) { fail(`rollback manifest entry missing: ${rel}`); continue; }
    if (sha(fs.readFileSync(file)) !== match[1].toLowerCase()) fail(`rollback sha256 mismatch: ${rel}`);
  }
  ok(`v6 tag ${opts.tag} + rollback package description verified`);
}

function flattenTests(node, out = []) {
  for (const test of node.tests || []) out.push(test);
  for (const spec of node.specs || []) for (const test of spec.tests || []) out.push(test);
  for (const suite of node.suites || []) flattenTests(suite, out);
  return out;
}

function validateGoE2e(report) {
  const stats = report.stats || {};
  const tests = flattenTests(report);
  const total = tests.length;
  const passed = stats.expected ?? 0;
  const failed = stats.unexpected ?? 0;
  const skipped = stats.skipped ?? 0;
  const flaky = stats.flaky ?? 0;
  // The Go suite must cover at least the 30 legacy semantic paths; extra
  // paths (app/flow/flow2/parity30) are welcome but never required to be
  // exactly 30. Zero skip/flake/fail is the hard gate (taskbook A07).
  if (total < 30 || passed !== total || failed !== 0 || skipped !== 0 || flaky !== 0) {
    fail(`Go e2e evidence is not clean: total=${total} passed=${passed} failed=${failed} skipped=${skipped} flaky=${flaky} (need >=30 paths, 0 fail/skip/flaky)`);
  }
  for (const test of tests) {
    if (test.status && test.status !== 'expected') fail(`Go e2e test not passed: ${test.title || '(untitled)'} (${test.status})`);
  }
  const testDir = report.config && report.config.projects && report.config.projects[0]
    ? report.config.projects[0].testDir : '';
  if (!/(^|\/)e2e-g11$/.test(String(testDir).replace(/\\/g, '/'))) {
    fail(`Go e2e evidence is not the Go wasm suite (testDir=${testDir || 'unknown'})`);
  }
  if (total >= 30 && failed === 0 && skipped === 0 && flaky === 0) {
    ok(`Go e2e evidence: ${total}/${total} passed (>=30 paths)`);
  }
}

function validateE2e(report) {
  const stats = report.stats || {};
  const tests = flattenTests(report);
  const total = tests.length;
  const passed = stats.expected ?? 0;
  const failed = stats.unexpected ?? 0;
  const skipped = stats.skipped ?? 0;
  const flaky = stats.flaky ?? 0;
  if (passed !== 30 || failed !== 0 || skipped !== 0 || flaky !== 0 || total !== 30) {
    fail(`e2e evidence is not 30/30: total=${total} passed=${passed} failed=${failed} skipped=${skipped} flaky=${flaky}`);
  }
  for (const test of tests) {
    if (test.status && test.status !== 'expected') fail(`e2e test not passed: ${test.title || '(untitled)'} (${test.status})`);
  }
  const testDir = report.config && report.config.projects && report.config.projects[0]
    ? report.config.projects[0].testDir : '';
  if (!/(^|\/)e2e$/.test(String(testDir).replace(/\\/g, '/'))) {
    fail(`e2e evidence is not the legacy 30-path suite (testDir=${testDir || 'unknown'})`);
  }
  if (passed === 30 && failed === 0 && skipped === 0 && flaky === 0 && total === 30) {
    ok('legacy e2e evidence: 30/30 passed');
  }
}

function goldenAnchors() {
  const file = path.join(root, 'tests', 'golden', 'v6', 'anchors', 'calibration-6.json');
  const rows = readJson(file);
  if (!Array.isArray(rows) || rows.length !== 6) { fail('frozen six-anchor fixture is missing or not 6 rows'); return []; }
  for (let i = 0; i < ANCHOR_SHAPE.length; i++) {
    const [id, metric, target] = ANCHOR_SHAPE[i];
    const row = rows[i];
    if (!row || row.id !== id || row.metric !== metric || row.target !== target) {
      fail(`frozen anchor ${i} drifted: ${JSON.stringify(row && {id: row.id, metric: row.metric, target: row.target})}`);
    }
    const value = row.result && row.result[metric];
    if (!Number.isFinite(value)) fail(`${id}/${metric}: frozen result missing`);
    if (row.result && !row.result.landed) fail(`${id}/${metric}: frozen result did not land`);
    if (TARGETS[i] !== target) fail(`calibration target ${i} changed: ${target}`);
  }
  return rows;
}

function validateAnchors(opts, rows) {
  const ts = readText(path.join(opts.evidenceDir, FILES.v6Anchors)).split(/\r?\n/)
    .filter((line) => line.includes('试玩') && line.includes('目标'));
  if (ts.length !== 6) fail(`TS/v6 anchor report has ${ts.length} rows, expected 6`);
  for (let i = 0; i < Math.min(ts.length, rows.length); i++) {
    const match = ts[i].match(/^(\S+)\s+试玩\s+([\d.]+)\s*(m|s).*目标\s+([\d.]+)\s*(m|s)/);
    if (!match) { fail(`TS/v6 anchor row unparsable: ${ts[i]}`); continue; }
    const row = rows[i];
    const unit = row.metric === 'distance' ? 'm' : 's';
    if (match[1] !== row.id) fail(`TS/v6 anchor ${i} id ${match[1]} != ${row.id}`);
    if (match[3] !== unit || match[5] !== unit) fail(`TS/v6 anchor ${i} unit mismatch (${match[3]}/${match[5]} != ${unit})`);
    if (Number(match[2]).toFixed(2) !== row.result[row.metric].toFixed(2)) {
      fail(`TS/v6 anchor ${i} value ${match[2]} != frozen ${row.result[row.metric].toFixed(2)}`);
    }
    if (Number(match[4]) !== row.target) fail(`TS/v6 anchor ${i} target ${match[4]} != ${row.target}`);
  }

  const goText = readText(path.join(opts.evidenceDir, FILES.v7Anchors));
  const goLines = goText.split(/\r?\n/).filter((line) => /\s(OK|FAIL)$/.test(line));
  if (goLines.length !== 6) fail(`Go/v7 anchor report has ${goLines.length} rows, expected 6`);
  for (let i = 0; i < Math.min(goLines.length, rows.length); i++) {
    const cols = goLines[i].trim().split(/\s+/);
    const row = rows[i];
    if (cols.length < 6) { fail(`Go/v7 anchor row unparsable: ${goLines[i]}`); continue; }
    if (cols[0] !== row.id || cols[1] !== row.metric) fail(`Go/v7 anchor ${i} shape mismatch: ${goLines[i]}`);
    if (Number(cols[2]) !== row.target) fail(`Go/v7 anchor ${i} target ${cols[2]} != ${row.target}`);
    if (cols[5] !== 'OK') fail(`Go/v7 anchor ${i} status ${cols[5]}`);
  }
  if (!/calibrate-go:\s*6\/6 anchors match frozen values and target order of magnitude/.test(goText)) {
    fail('Go/v7 calibrate summary missing 6/6 confirmation');
  }
  if (ts.length === 6 && goLines.length === 6) ok('six anchors: frozen target/values, TS v6 and Go v7 reports agree');
}

function validateV7Fixtures() {
  const dir = path.join(root, 'tests', 'golden', 'v7');
  const manifestBytes = fixtureBytes(path.join(dir, 'MANIFEST.json'));
  const selfHash = readText(path.join(dir, 'MANIFEST.sha256')).trim().split(/\s+/)[0];
  if (sha(manifestBytes) !== selfHash) fail('v7 MANIFEST.sha256 mismatch');
  const manifest = JSON.parse(manifestBytes.toString('utf8'));
  const counts = manifest.counts || {};
  if (counts.flightModelVersion !== 7 || counts.foldEngineVersion !== 6) fail('v7 manifest versions are not 7/6');
  if (counts.planes !== 7 || counts.fixtureFiles !== 3 || counts.fnvEntries !== 21) fail('v7 manifest counts are not 7/3/21');
  for (const entry of manifest.files || []) {
    const buf = fixtureBytes(path.join(dir, entry.path));
    if (buf.length !== entry.bytes || sha(buf) !== entry.sha256) fail(`v7 fixture hash/bytes mismatch: ${entry.path}`);
  }

  const v6sig = readJson(path.join(root, 'tests', 'golden', 'v6', 'signatures.json'));
  const v7sig = readJson(path.join(dir, 'signatures.json'));
  const fnv = readJson(path.join(dir, 'fnv.json'));
  if (!v6sig || !v7sig || !fnv) return;
  const ids = Object.keys(v6sig).filter((id) => id !== '__designSample');
  if (ids.length !== 7) fail(`v6 signature plane count ${ids.length} != 7`);
  for (const id of ids) {
    const old = v6sig[id];
    const next = v7sig[id];
    if (!next) { fail(`v7 signature missing ${id}`); continue; }
    if (next.foldSignature !== old.programSignature || next.programSignature !== old.programSignature
      || next.legacyFullSteps !== old.legacyFullSteps) fail(`${id}: v7 signatures differ from frozen v6`);
    if (next.flightModelVersion !== 7 || next.foldEngineVersion !== 6) fail(`${id}: v7 version keys are not 7/6`);
    const wantedGhost = old.ghostKey.replace('-f5-a6', '-f6-a7');
    if (next.legacyGhostKey !== old.ghostKey || next.ghostKey !== wantedGhost || !next.ghostKey.endsWith('-f6-a7')) {
      fail(`${id}: v7/-f6-a7 ghost key parity failed`);
    }
    if (fnv[`program:${id}`] !== next.programSignature) fail(`${id}: v7 program FNV mismatch`);
    if (fnv[`full:${id}`] !== next.legacyFullSteps) fail(`${id}: v7 full-steps FNV mismatch`);
    if (fnv[`ghostKey:${id}`] !== fnv1aUtf16(next.ghostKey)) fail(`${id}: v7 ghost-key UTF-16 FNV mismatch`);
  }
  if (fnv1aUtf16('A') !== 'c40bf6cc') fail('UTF-16 FNV implementation self-check failed');

  const raw = readJson(path.join(dir, 'rawbytes.json'));
  if (!raw) return;
  for (const [key, entry] of Object.entries(raw)) {
    if (!entry || typeof entry.json !== 'string') { fail(`v7 rawbytes case malformed: ${key}`); continue; }
    if (sha(Buffer.from(entry.json, 'utf8')) !== entry.sha256) fail(`v7 rawbytes sha256 mismatch: ${key}`);
    if (!key.startsWith('share:')) continue; // __designSample has no version keys by design
    let parsed;
    try { parsed = JSON.parse(entry.json); }
    catch (err) { fail(`v7 rawbytes json invalid: ${key}`); continue; }
    if (parsed.foldEngineVersion !== 6 || parsed.modelVersion !== 7) fail(`v7 rawbytes version keys wrong: ${key}`);
  }
  ok('v7 signatures / UTF-16 FNV / raw bytes match frozen v6 + 7/6 key shape');
}

function validate(opts) {
  const manifestFile = path.join(opts.evidenceDir, FILES.manifest);
  if (!fs.existsSync(manifestFile)) { fail(`missing evidence manifest ${manifestFile}`); return; }
  const manifest = readJson(manifestFile);
  if (!manifest) return;
  if (manifest.schema !== 'foldfly-cutover-evidence/1' && manifest.schema !== 'foldfly-cutover-evidence/2') fail('unexpected evidence manifest schema');
  if (manifest.tag !== opts.tag) fail(`evidence tag ${manifest.tag} != ${opts.tag}`);
  const listed = new Set();
  for (const entry of manifest.files || []) {
    listed.add(entry.path);
    const file = path.join(opts.evidenceDir, entry.path);
    if (!fs.existsSync(file)) { fail(`evidence file missing: ${entry.path}`); continue; }
    const buf = fs.readFileSync(file);
    if (buf.length !== entry.bytes || sha(buf) !== entry.sha256) fail(`evidence hash/bytes mismatch: ${entry.path}`);
  }
  for (const rel of [FILES.baseline, FILES.e2e, FILES.v6Anchors, FILES.v7Anchors]) {
    if (!listed.has(rel)) fail(`evidence manifest missing entry: ${rel}`);
  }
  if (manifest.schema === 'foldfly-cutover-evidence/2') {
    if (!listed.has(FILES.goE2e)) fail(`evidence manifest missing entry: ${FILES.goE2e}`);
    if (!/^[0-9a-f]{64}$/.test(String(manifest.wasmSha256 || ''))) fail('evidence wasmSha256 missing or malformed');
    if (!manifest.candidateSha) fail('evidence candidateSha missing');
    else if (manifest.candidateSha !== manifest.commit) fail('evidence candidateSha != tag commit');
  }
  const tc = manifest.toolchain || {};
  if (!/go1\.27\.4/.test(String(tc.go || ''))) fail(`evidence toolchain go mismatch: ${tc.go}`);
  if (tc.node !== process.version) {
    let pinned = '.nvmrc';
    try { pinned = readText(path.join(root, '.nvmrc')).trim(); } catch (_) { /* keep default */ }
    fail(`evidence toolchain node mismatch: ${tc.node} != ${process.version} (repo pins ${pinned} via .nvmrc/CI; switch with nvm use, then re-run)`);
  }
  const tagCommit = gitCommit(opts.tag);
  if (!tagCommit) fail(`v6 tag ${opts.tag} cannot be resolved`);
  else if (tagCommit !== manifest.commit) fail('evidence commit != current v6 tag commit');
  else ok(`v6 tag ${opts.tag} resolved to ${tagCommit.slice(0, 8)}`);

  validateDocs();
  const baselineFile = path.join(opts.evidenceDir, FILES.baseline);
  if (!fs.existsSync(baselineFile)) { fail(`missing ${FILES.baseline}`); return; }
  const baseline = readJson(baselineFile);
  if (!baseline) return;
  if (baseline.tag !== opts.tag || baseline.commit !== manifest.commit) fail('baseline evidence tag/commit mismatch');
  validateRollback(opts, baseline);

  const e2eFile = path.join(opts.evidenceDir, FILES.e2e);
  if (!fs.existsSync(e2eFile)) fail(`missing ${FILES.e2e}`);
  else {
    const report = readJson(e2eFile);
    if (report) validateE2e(report);
  }

  const goE2eFile = path.join(opts.evidenceDir, FILES.goE2e);
  if (manifest.schema === 'foldfly-cutover-evidence/2') {
    // Schema v2 separates legacy30 from the Go suite: a v2 manifest
    // without Go evidence must fail, never fall back to the legacy file.
    if (!fs.existsSync(goE2eFile)) fail(`missing ${FILES.goE2e} (schema v2 requires separate Go evidence)`);
    else {
      const report = readJson(goE2eFile);
      if (report) validateGoE2e(report);
    }
  }

  const rows = goldenAnchors();
  if (!fs.existsSync(path.join(opts.evidenceDir, FILES.v6Anchors))) fail(`missing ${FILES.v6Anchors}`);
  else if (!fs.existsSync(path.join(opts.evidenceDir, FILES.v7Anchors))) fail(`missing ${FILES.v7Anchors}`);
  else validateAnchors(opts, rows);

  validateV7Fixtures();
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  if (opts.collect) {
    collect(opts);
    // Collection intentionally continues into validation so a failed command is
    // reported with the exact evidence that will be uploaded to CI.
  }
  validate(opts);
  if (failures) {
    console.error(`preflight-cutover: FAIL (${failures} check(s), ${warnings} warning(s)); go-cutover blocked`);
    process.exit(1);
  }
  console.log(`preflight-cutover: OK (${warnings} warning(s)): v6 tag/rollback notes, legacy30 + Go>=30 e2e, six anchors, v7 signature/FNV parity`);
}

main();
