/**
 * v7 A-level fixture gate: MANIFEST self-hash, per-file SHA-256 and read-only bits.
 * --reload regenerates the Go vectors and requires byte-identical output.
 */
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const {execFileSync} = require('node:child_process');

const root = path.resolve(__dirname, '..');
const dir = path.join(root, 'tests', 'golden', 'v7');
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
    if (process.platform !== 'win32' && (fs.statSync(file).mode & 0o222)) fail(`not read-only ${entry.path}`);
  }
  return {manifest, parsed};
}

const before = snapshot();
if (process.argv.includes('--reload')) {
  console.log('Reload self-check: re-running Go v7 exporter…');
  execFileSync('go', ['run', './cmd/tools/export-v7'], {
    cwd: root, stdio: 'inherit',
    env: {...process.env, FOLDFLY_ASSERT_V7_CONSTANTS: '1'},
  });
  const after = snapshot();
  if (after.manifest !== before.manifest) fail('reload: MANIFEST.json bytes changed');
  const hashes = JSON.parse(fs.readFileSync(path.join(dir, 'MANIFEST.json'), 'utf8')).files;
  for (let i = 0; i < hashes.length; i++) {
    if (hashes[i].sha256 !== before.parsed.files[i].sha256) fail(`reload: hash changed ${hashes[i].path}`);
  }
}
if (failures) { console.error(`verify-v7: ${failures} failure(s)`); process.exit(1); }
console.log(`verify-v7: OK (${before.parsed.files.length} files, v${before.parsed.counts.flightModelVersion}/f${before.parsed.counts.foldEngineVersion})`);
