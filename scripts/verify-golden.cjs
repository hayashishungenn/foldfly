/**
 * G1 黄金夹具只读校验。
 * node scripts/verify-golden.cjs          校验 MANIFEST + 逐文件 SHA-256 + 只读权限
 * node scripts/verify-golden.cjs --reload 在隔离临时目录重导出并做重载自检（不改冻结夹具）
 *
 * 重载自检的平台策略：
 * - 记录平台（MANIFEST.toolchain: win32 + node v26.13.1）：逐字节/逐 SHA 必须一致。
 * - 其他平台（V8 超越函数末位差异）：冻结夹具字节不得改变；对导出结果执行
 *   逐字段数值门禁：所有 JSON/JSONL 结构一致、数字误差 ≤1e-8、非有限值拒绝，
 *   仅允许平台相关哈希字符串（*.sha256 / *.actualSha256）与 rawbytes 字节表示不同；
 *   五条轨迹额外逐样本 × 19 物理字段核对，并输出最大差值与最坏样本。
 * 导出器的输出始终先写到隔离临时目录，只有全部检查通过才允许（记录平台上）发布。
 */
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const crypto = require('node:crypto');
const {execFileSync} = require('node:child_process');

const root = path.resolve(__dirname, '..');
const dir = path.join(root, 'tests', 'golden', 'v6');
const RECORDING_NODE = 'v26.13.1';
const isRecordingPlatform = process.platform === 'win32' && process.version === RECORDING_NODE;
const TOL = 1e-8;
const LEGACY_FIELDS = ['t', 'x', 'y', 'pitch', 'z', 'psi', 'phi', 'vx', 'vy', 'vz', 'alpha', 'beta', 'airSpeed', 'q', 'cl', 'cd', 'ax', 'ay', 'az'];
const sha = (buf) => crypto.createHash('sha256').update(buf).digest('hex');
let failures = 0;
function fail(msg) { console.error(`FAIL ${msg}`); failures++; }

function snapshot() {
  const manifest = fs.readFileSync(path.join(dir, 'MANIFEST.json'), 'utf8');
  const expected = fs.readFileSync(path.join(dir, 'MANIFEST.sha256'), 'utf8').trim().split(/\s+/)[0];
  if (sha(Buffer.from(manifest)) !== expected) fail('MANIFEST.sha256 mismatch');
  const parsed = JSON.parse(manifest);
  for (const entry of parsed.files) {
    const file = path.join(dir, entry.path);
    if (!fs.existsSync(file)) { fail(`missing ${entry.path}`); continue; }
    const buf = fs.readFileSync(file);
    if (buf.length !== entry.bytes) fail(`byte count mismatch ${entry.path}`);
    if (sha(buf) !== entry.sha256) fail(`sha256 mismatch ${entry.path}`);
    // Git does not preserve the exporter's 0o444 bit on Windows checkouts,
    // and Node reports the Windows readonly attribute through mode bits that
    // do not round-trip chmod(0o444) on runner images. Byte/hash identity is
    // the integrity gate on win32; the POSIX write-bit check stays strict.
    if (process.platform !== 'win32' && (fs.statSync(file).mode & 0o222)) fail(`not read-only ${entry.path}`);
  }
  return {manifest, manifestSha: expected, parsed};
}

// --- non-recording-platform field gate -------------------------------------

function newStats() {
  return {maxDiff: 0, worst: '', struct: 0, strings: 0, stringPaths: [], over: 0, nonFinite: 0, examples: []};
}

function structuralOnlyDiff(rel, frozen, staged, stats) {
  if (typeof frozen !== typeof staged) { stats.struct++; if (stats.examples.length < 5) stats.examples.push(`${rel}: type ${typeof frozen} != ${typeof staged}`); return; }
  if (frozen === null || typeof frozen !== 'object') return;
  if (Array.isArray(frozen) !== Array.isArray(staged)) { stats.struct++; return; }
  if (Array.isArray(frozen)) {
    if (frozen.length !== staged.length) { stats.struct++; if (stats.examples.length < 5) stats.examples.push(`${rel}: array length ${frozen.length} != ${staged.length}`); return; }
    for (let i = 0; i < frozen.length; i++) structuralOnlyDiff(`${rel}[${i}]`, frozen[i], staged[i], stats);
    return;
  }
  const ka = Object.keys(frozen), kb = Object.keys(staged);
  if (ka.length !== kb.length || ka.some((k) => !(k in staged))) { stats.struct++; if (stats.examples.length < 5) stats.examples.push(`${rel}: object keys differ`); return; }
  for (const k of ka) structuralOnlyDiff(`${rel}.${k}`, frozen[k], staged[k], stats);
}

function deepTolerantDiff(rel, pathName, frozen, staged, stats) {
  if (typeof frozen === 'number' && typeof staged === 'number') {
    if (!Number.isFinite(frozen) || !Number.isFinite(staged)) {
      stats.nonFinite++;
      if (stats.examples.length < 5) stats.examples.push(`${pathName}: non-finite number`);
      return;
    }
    const d = Math.abs(frozen - staged);
    if (d > stats.maxDiff) { stats.maxDiff = d; stats.worst = pathName; }
    if (d > TOL) {
      stats.over++;
      if (stats.examples.length < 5) stats.examples.push(`${pathName}: diff ${d} > ${TOL} (${frozen} vs ${staged})`);
    }
    return;
  }
  if (typeof frozen !== typeof staged || frozen === null || staged === null) {
    if (frozen !== staged) { stats.struct++; if (stats.examples.length < 5) stats.examples.push(`${pathName}: ${frozen} != ${staged}`); }
    return;
  }
  if (Array.isArray(frozen)) {
    if (!Array.isArray(staged) || frozen.length !== staged.length) {
      stats.struct++;
      if (stats.examples.length < 5) stats.examples.push(`${pathName}: array length ${frozen.length} != ${staged && staged.length}`);
      return;
    }
    for (let i = 0; i < frozen.length; i++) deepTolerantDiff(rel, `${pathName}[${i}]`, frozen[i], staged[i], stats);
    return;
  }
  if (typeof frozen === 'object') {
    const ka = Object.keys(frozen), kb = Object.keys(staged);
    if (ka.length !== kb.length || ka.some((k) => !(k in staged))) {
      stats.struct++;
      if (stats.examples.length < 5) stats.examples.push(`${pathName}: object keys differ`);
      return;
    }
    for (const k of ka) deepTolerantDiff(rel, pathName ? `${pathName}.${k}` : k, frozen[k], staged[k], stats);
    return;
  }
  if (typeof frozen === 'string') {
    if (frozen !== staged) {
      // toPrecision(17) round-trip fixtures store numbers as strings: compare
      // them numerically at the same tolerance instead of by text.
      const na = Number(frozen), nb = Number(staged);
      if (frozen.trim() !== '' && staged.trim() !== '' && Number.isFinite(na) && Number.isFinite(nb)) {
        const d = Math.abs(na - nb);
        if (d > stats.maxDiff) { stats.maxDiff = d; stats.worst = pathName; }
        if (d > TOL) {
          stats.over++;
          if (stats.examples.length < 5) stats.examples.push(`${pathName}: numeric string diff ${d} > ${TOL}`);
        }
        return;
      }
      // Platform-pinned serialized digests may differ on a non-recording V8;
      // every other string (ids, keys, dates, labels) must match exactly.
      if (pathName === 'sha256' || pathName.endsWith('.sha256') || pathName.endsWith('.actualSha256')) {
        stats.strings++;
        if (stats.stringPaths.length < 8) stats.stringPaths.push(pathName);
        return;
      }
      stats.struct++;
      if (stats.examples.length < 5) stats.examples.push(`${pathName}: string ${JSON.stringify(frozen).slice(0, 48)} != ${JSON.stringify(staged).slice(0, 48)}`);
    }
    return;
  }
  if (frozen !== staged) {
    stats.struct++;
    if (stats.examples.length < 5) stats.examples.push(`${pathName}: ${frozen} != ${staged}`);
  }
}

function tolerantFileCompare(rel, frozenFile, stagedFile, stats) {
  if (rel === 'rawbytes.json') {
    // Raw byte dumps encode number text lengths; only structure is comparable.
    structuralOnlyDiff(rel, JSON.parse(fs.readFileSync(frozenFile, 'utf8')), JSON.parse(fs.readFileSync(stagedFile, 'utf8')), stats);
    stats.rawbytesStructuralOnly = true;
    return;
  }
  if (rel.endsWith('.jsonl')) {
    const fa = fs.readFileSync(frozenFile, 'utf8').split('\n');
    const fb = fs.readFileSync(stagedFile, 'utf8').split('\n');
    if (fa.length !== fb.length) { fail(`jsonl line count ${rel}: ${fa.length} vs ${fb.length}`); return; }
    let lines = 0;
    for (let i = 0; i < fa.length; i++) {
      if (fa[i] === '' && fb[i] === '') continue;
      deepTolerantDiff(rel, `line${i}`, JSON.parse(fa[i]), JSON.parse(fb[i]), stats);
      lines++;
    }
    stats.lines = lines;
    return;
  }
  deepTolerantDiff(rel, '', JSON.parse(fs.readFileSync(frozenFile, 'utf8')), JSON.parse(fs.readFileSync(stagedFile, 'utf8')), stats);
}

function verifyTrajectoryFieldGate(stagedDir) {
  let samples = 0, maxDiff = 0, worst = '', over = 0;
  for (const id of ['dart', 'suzanne', 'mach5', 'skyking', 'zerofighter']) {
    const frozenFile = path.join(dir, 'trajectories', `${id}.json`);
    const stagedFile = path.join(stagedDir, 'trajectories', `${id}.json`);
    if (!fs.existsSync(stagedFile)) { fail(`staged trajectory missing ${id}`); continue; }
    const a = JSON.parse(fs.readFileSync(frozenFile, 'utf8'));
    const b = JSON.parse(fs.readFileSync(stagedFile, 'utf8'));
    if (b.spec?.id !== id || b.spec?.n !== a.spec?.n || b.spec?.angle !== a.spec?.angle || b.spec?.speed !== a.spec?.speed || b.spec?.gsm !== a.spec?.gsm) {
      fail(`trajectory spec changed ${id}`);
    }
    if (!Array.isArray(b.projections) || b.projections.length !== a.projections.length) {
      fail(`trajectory sample count changed ${id}: ${b.projections?.length} vs ${a.projections?.length}`);
      continue;
    }
    for (let i = 0; i < a.projections.length; i++) {
      for (const field of LEGACY_FIELDS) {
        const va = a.projections[i][field], vb = b.projections[i][field];
        if (typeof va !== 'number' || typeof vb !== 'number' || !Number.isFinite(va) || !Number.isFinite(vb)) {
          fail(`trajectory ${id} sample ${i}.${field} non-finite/missing`);
          continue;
        }
        const d = Math.abs(va - vb);
        if (d > maxDiff) { maxDiff = d; worst = `${id}[${i}].${field}`; }
        if (d > TOL) {
          over++;
          if (over <= 3) fail(`trajectory ${id} sample ${i}.${field} diff ${d} > ${TOL}`);
        }
      }
      samples++;
    }
    for (const key of ['distance', 'duration', 'height']) {
      const d = Math.abs(a.summary[key] - b.summary[key]);
      if (!Number.isFinite(b.summary[key]) || d > TOL) fail(`trajectory ${id} summary.${key} diff ${d}`);
      if (d > maxDiff) { maxDiff = d; worst = `${id}.summary.${key}`; }
    }
    if (a.summary.landed !== b.summary.landed) fail(`trajectory ${id} landed flag differs`);
  }
  return {samples, maxDiff, worst, over};
}

function reloadCheck() {
  const stagingDir = fs.mkdtempSync(path.join(os.tmpdir(), 'foldfly-golden-stage-'));
  console.log(`Reload self-check: staging TS/v6 exporter -> ${stagingDir}`);
  const cli = path.join(root, 'node_modules', 'vite-node', 'dist', 'cli.mjs');
  let ok = false;
  try {
    execFileSync(process.execPath, [cli, 'scripts/export-golden.ts', `--out=${stagingDir}`], {cwd: root, stdio: 'inherit'});
    const after = snapshot();
    if (after.manifest !== beforeManifest) fail('reload: frozen MANIFEST.json bytes changed');
    if (after.manifestSha !== beforeManifestSha) fail('reload: frozen MANIFEST.sha256 changed');
    const stagedManifestRaw = fs.readFileSync(path.join(stagingDir, 'MANIFEST.json'), 'utf8');
    if (isRecordingPlatform) {
      if (stagedManifestRaw !== beforeManifest) fail('reload: MANIFEST.json bytes differ from frozen (recording platform)');
      for (const entry of beforeParsed.files) {
        const stagedFile = path.join(stagingDir, entry.path);
        if (!fs.existsSync(stagedFile)) { fail(`reload: missing staged ${entry.path}`); continue; }
        const buf = fs.readFileSync(stagedFile);
        if (buf.length !== entry.bytes) fail(`reload: byte count changed ${entry.path}`);
        if (sha(buf) !== entry.sha256) fail(`reload: hash changed ${entry.path}`);
      }
      console.log(`Reload self-check: recording platform (${process.platform} + ${process.version}) byte/hash identical`);
    } else {
      console.log(`Reload self-check: non-recording platform (${process.platform} + ${process.version}); frozen V8 hash recorded on win32 + ${RECORDING_NODE}`);
      const stats = newStats();
      let differing = 0;
      for (const entry of beforeParsed.files) {
        const frozenFile = path.join(dir, entry.path);
        const stagedFile = path.join(stagingDir, entry.path);
        if (!fs.existsSync(stagedFile)) { fail(`reload: missing staged ${entry.path}`); continue; }
        const fa = fs.readFileSync(frozenFile), fb = fs.readFileSync(stagedFile);
        if (fa.equals(fb)) continue;
        differing++;
        if (entry.path.endsWith('.json') || entry.path.endsWith('.jsonl')) {
          const before = {struct: stats.struct, over: stats.over, nonFinite: stats.nonFinite, examples: stats.examples.length};
          tolerantFileCompare(entry.path, frozenFile, stagedFile, stats);
          if (stats.struct > before.struct) fail(`reload: structural/string drift in ${entry.path}: ${stats.examples.slice(-1)[0] || ''}`);
        } else {
          fail(`reload: non-JSON file changed on non-recording platform: ${entry.path}`);
        }
      }
      const traj = verifyTrajectoryFieldGate(stagingDir);
      if (stats.nonFinite > 0) fail(`reload: ${stats.nonFinite} non-finite numbers in staged export`);
      if (stats.over > 0) fail(`reload: ${stats.over} numbers exceed ${TOL} tolerance (worst ${stats.worst} = ${stats.maxDiff})`);
      console.log(`Reload field gate: files differing=${differing}/${beforeParsed.files.length} (all numeric drift <= ${TOL}); maxDiff=${stats.maxDiff} worst=${stats.worst || 'none'}`);
      if (stats.lines) console.log(`Reload field gate: empirical jsonl lines=${stats.lines}`);
      console.log(`Reload trajectory gate: ${traj.samples} samples x ${LEGACY_FIELDS.length} fields, maxDiff=${traj.maxDiff} worst=${traj.worst} over=${traj.over}`);
      console.log(`Reload platform drift: hash strings differing=${stats.strings} (${stats.stringPaths.join(', ') || 'none'}); rawbytes structure-only=${stats.rawbytesStructuralOnly ? 'yes' : 'no'}`);
      if (failures === 0) console.log('Reload self-check: PASS (field-wise cross-platform gate; exact hashes remain enforced on the recording platform)');
    }
    ok = failures === 0;
  } catch (err) {
    ok = false;
    fail(`reload exporter failed: ${err.message}`);
  } finally {
    if (ok) fs.rmSync(stagingDir, {recursive: true, force: true});
    else console.error(`Staged export kept for diagnosis: ${stagingDir}`);
  }
}

const before = snapshot();
const beforeManifest = before.manifest;
const beforeManifestSha = sha(Buffer.from(beforeManifest));
const beforeParsed = before.parsed;
if (process.argv.includes('--reload')) reloadCheck();
if (failures) { console.error(`verify-golden: ${failures} failure(s)`); process.exit(1); }
console.log(`verify-golden: OK (${beforeParsed.files.length} files, ${beforeParsed.counts.empiricalGridPoints} empirical points)`);
