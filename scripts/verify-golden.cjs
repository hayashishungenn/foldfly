/**
 * G1 黄金夹具只读校验。
 * node scripts/verify-golden.cjs          校验 MANIFEST + 逐文件 SHA-256 + 只读权限
 * node scripts/verify-golden.cjs --reload 再导出一次并做逐字节重载自检
 */
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const {execFileSync} = require('node:child_process');

const root = path.resolve(__dirname, '..');
const dir = path.join(root, 'tests', 'golden', 'v6');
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
  return {manifest, parsed};
}

const before = snapshot();
if (process.argv.includes('--reload')) {
  console.log('Reload self-check: re-running TS/v6 exporter…');
  const cli = path.join(root, 'node_modules', 'vite-node', 'dist', 'cli.mjs');
  execFileSync(process.execPath, [cli, 'scripts/export-golden.ts'], {cwd: root, stdio: 'inherit'});
  const after = snapshot();
  if (after.manifest !== before.manifest) fail('reload: MANIFEST.json bytes changed');
  // Compare against pre-reload hashes recorded in the first manifest.
  const hashes = JSON.parse(fs.readFileSync(path.join(dir, 'MANIFEST.json'), 'utf8')).files;
  for (let i = 0; i < hashes.length; i++) {
    if (hashes[i].sha256 !== before.parsed.files[i].sha256) fail(`reload: hash changed ${hashes[i].path}`);
  }
}
if (failures) { console.error(`verify-golden: ${failures} failure(s)`); process.exit(1); }
console.log(`verify-golden: OK (${before.parsed.files.length} files, ${before.parsed.counts.empiricalGridPoints} empirical points)`);
